# Projects, phase 3: filing into a project, CLI and MCP: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A person files work into a maku project from a coding agent (`handoff({project})`), from the web UI (New task on the project page) and from the terminal (`maku start --project`), and reads projects from the CLI (`maku projects`, `--project` on `rooms` and `needs`, a Project line in `maku status`) and from MCP (`project` on `rooms_list` and `inbox`).

**Architecture:** The broker resolves `project` (an id, `owner/name#N` or the umbrella's URL) before anything is planned, stored or filed: it must name an open project the caller may see and whose umbrella repository they may write, in the same GitHub owner as the plan's repository. The project's id is kept in the stored handoff's argument document and re-resolved at every later door (`handoff_check`, the HTTP check, the web start). Whoever files the issue (the developer's `gh`, or the broker's App for the web), one new factory route, `POST /v1/projects/{project}/members`, links it under the umbrella as a GitHub sub-issue: the factory re-reads the `Project` object, checks the caller again (read to see the project, write on the umbrella's repository and on the issue's to add to it) and calls the umbrella repository's forge with the issue's numeric id. A link that fails leaves the issue filed and is reported per issue as `project_link_failed`.

**Tech Stack:** Go (stdlib `testing`, controller-runtime's fake client, `httptest`, `forgetest.Fake`), vanilla TypeScript with vitest and jsdom, Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-16-projects-design.md`](../specs/2026-12-16-projects-design.md), decisions 6 and 13 and the section "Handoff, CLI and MCP (phase 3)". Builds on [phase 0](2026-12-16-projects-phase0-plan.md), [phase 1](2026-12-16-projects-phase1-plan.md) and [phase 2](2026-12-16-projects-phase2-plan.md), all merged when this plan runs.

## Global Constraints

- **TDD.** Each task writes the failing test first, runs it, then the least code that passes it.
- **Tests:** stdlib `testing` only, table-driven, hand-written fakes, `httptest` for HTTP, `forgetest.Fake` for the factory's GitHub. `go test -race -count=1`. Web: vitest, jsdom, a fake `fetch`.
- **Gate:** `task check` exits 0 before each PR is opened (it needs a running Docker daemon for the store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- **Heavy suites one at a time.** Run the package-scoped `go test` commands of a task, never two suites in parallel; `task check` only once per PR.
- **SPDX:** every new `.go` and `web/src/*.ts` or `web/test/*.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- **No leak.** A project that does not exist and one the caller may not see get the same refusal, word for word, on every door: `project_unknown`. Nothing is logged, counted, traced or put in an error but codes and ids: never an issue's title or body. A project's title is untrusted GitHub text: the web sets it with `textContent`, the CLI prints it through `internal/roomview` or `maku.SafeText`, and a tool's text never carries it: text names a project by its id or its umbrella reference, and the title travels in structured results as data, as a room row's title does.
- **No secret on argv.** The broker calls the factory with the caller's own token in the `Authorization` header (`runrequest.Factory.call`); nothing new reads a token from a flag.
- **No migration.** The project id is stored in the `handoffs.args` JSON document. No grant, no RLS policy and no `atlas.sum` change.
- **Seams:** no platform constant enters `internal/projectwire`; the label, the namespace and the factory URL are config.
- **One branch and one PR per slice**, in the order of the Slices table. Conventional Commits. PR titles and bodies in English. No `Co-Authored-By` trailer and no "Generated with" line.
- **Never** run a command with `HOME=...` or `env -i`.
- **Web strings** pass `web/test/vocabulary.test.ts` (no "profile", no "tier <name>").
- **Reader pages** pass `task docs`: no decision id, no per-row status tag, no dead link, none of "harness profile", "capability profile", "egress profile", "trio".

## Verified before planning (read at `2f82a2a1`)

Phases 0 to 2 are not on disk at this commit: what they add is cited from their plans, by task.

| Question | Answer |
|---|---|
| Who files a handoff's issues today? | Three paths, and the factory is only the third. (1) `maku mcp`'s `start` and the terminal `maku start` file with the developer's own `gh` (`internal/maku/start.go:505-540` `fileInOrder`, `:920-932` `GH`; `internal/app/maku.go:1320-1361`). (2) The web files through the broker's App: `s.IssueStarter.StartIssue` in `handoffStartRoute` (`internal/humanapi/handoff.go:1747`), wired to `internal/github`'s `App.CreateIssue` (`internal/app/access.go:98-112`, `internal/app/broker.go:427`). (3) A sponsored `run_create` calls `s.Tasks.CreateTask`, then the factory's `filer.CreateIssue` (`internal/humanapi/runcreate.go:312`, `:453`; `internal/factory/api/tasks.go:523`). |
| Is path 3 open to a human? | No, on both sides: `fileTasksWith` answers `unknown tool: run_create` to a caller that is not sponsored (`internal/humanapi/runcreate.go:224-226`), and `POST /v1/tasks` is `sponsored_only` (`internal/factory/api/tasks.go:115-119`). Phase 2 decided a sponsored principal sees no project (its deviation 6), so path 3 never carries one. |
| Does MCP `handoff` file anything? | No. It plans and stores (`handoffTool`, `internal/humanapi/handoff.go:265-392`); filing is `start`'s. So `project_link_failed` can only appear in a start's result. |
| How is a handoff stored for 24 h? | `store.Handoff{ID, Principal, Args, Plan json.RawMessage, Hash, CreatedAt, ExpiresAt}` (`internal/store/handoffs.go:21-27`); `saveHandoff` marshals the `intakeArgs` into `Args` (`internal/humanapi/handoff.go:826-848`) and `readHandoff` reads it back with a plain `json.Unmarshal` (`:861-864`). A new `intakeArgs` field needs no migration, and a row written before it reads as no project. `intakeArgs.Draft` is the precedent for a stored-only field (`internal/humanapi/intake.go:223-225`). |
| Which function re-validates a stored handoff? | `handoffCheckFor` (`internal/humanapi/handoff.go:1171-1337`): MCP `handoff_check` (`:1135-1169`), `POST /api/handoffs/{id}/check` (`:1578`), `POST /api/handoffs/{id}/start` (`:1657`) and `run_create`'s `fromHandoff` all call it. `newHandoffChecked` builds the one answer the two check doors share (`:182-195`). |
| How is a handoff refusal coded? | A `toolError("code: sentence")`: MCP shows it as is (`refusal`, `internal/humanapi/mcp.go:420-435`), and `writeHandoffError` answers `{"error": code, "message": ...}` with the code cut before the first colon (`internal/humanapi/handoff.go:1429-1441`), status `400`. |
| What does the web start answer? | `handoffStartResponse{Repository, Issue, URL, Labels, Viewer, Issues []handoffStartIssue}`, `Issues` only for more than one, each `{Index, Issue, URL, Labels}` (`internal/humanapi/handoff.go:1381-1395`, `:1780-1791`). |
| What do `maku mcp`'s `start` results look like? | A map: `{"filed": true, "url", "started", "next", ...}` for one issue (`internal/maku/start.go:757-805`), plus `"urls"` and `"issues": []FiledIssue` for a whole plan (`:542-610`); `FiledIssue{Index, URL, Issue, DependsOn}` (`:505-510`). `mcpwire.ToolResult` keeps the map as `structuredContent` and a `[]map[string]string` as `content` (`internal/mcpwire/mcpwire.go:142-151`). |
| Which broker tools does the relay call that are not listed? | `handoff_check`, `task_note`, `task_cancel`: dispatched by name in `mcpCall` (`internal/humanapi/mcp.go:355-360`), refused by the relay when a model calls them directly (`internal/maku/mcp.go:240-243`), pinned by `TestReplacedToolsAreGone` (`internal/maku/toollist_test.go:73`). |
| How does the factory API reach GitHub for one repository? | Through closures over `conns.get(repo)` on `api.Server`: `Forges func(repository string) IssueFiler` (`internal/factory/api/server.go:127`, wired at `internal/app/factory.go:697-701`), and `Answers`, `Commenters`, `Readers` the same way. A nil interface is returned for a repository with no connection, never a typed nil. |
| Does a filed issue's numeric id come back? | From the factory's `CreateIssue`, yes: `restIssue` sets `ID: i.GetID()` (`internal/factory/forge/github.go:511-542`). The two paths this plan links file elsewhere (`gh`, the broker's App) and return a number and a URL only, and no forge method reads one issue's id by number: `IssueState` reads the issue and drops it (`:727-741`). Task 2 adds `IssueID`. |
| What links a sub-issue? | `(*forge.GitHub).AddSubIssue(ctx, parent int, childID int64)` on the parent's repository (`internal/factory/forge/github.go:695-699`). The fake records `sub-issue <parent> <id>` and fails with `FailSubIssues`' error (`internal/factory/forge/forgetest/fake.go:612-624`); its `CreateIssue` gives ids of 9000 plus the number (`:489-504`). |
| How does a human-only factory route look? | `cancelTask` (`internal/factory/api/cancel.go:44-120`): `coordinationCaller`, `human_only` for a sponsored, internal or system caller, `decodeStrict`, `linkedLogin`, `actLoginWrites`, `failAct`, `reply`, `refuse` (`internal/factory/api/coordination.go:187-232`, `acts.go:684-701`, `server.go:372-380`). A read check is `s.reads(ctx, p, repository)` over `ReadChecker` (`internal/factory/api/evidence.go:39-72`). |
| How is a factory route switched off by config? | `gate(on, h)` in `Handler` answers `404` while `on(s.Cfg.Current())` is false (`internal/factory/api/server.go:245-253`). |
| How does the broker call the factory as the caller? | `runrequest.Factory.call(ctx, method, accessToken, path, body, out)`: `204` or `200` is success, anything else an `ErrRefused{Status, Reason}` whose reason is the factory's `error` when it matches `^[a-z][a-z_]{0,47}$`, else `refused`; an empty token is `ErrForbidden` (`internal/runrequest/coordination.go:80-123`). |
| Which test builders exist? | Broker: `setup(t, opts...) env` (`internal/humanapi/ws_test.go:310-355`), `header(user, kv...)`, `admin(user)`, `viaRoomctl(user, kv...)`, `call(t, e, h, tool, args) toolCall` (`mcpread_test.go:25`), `mcpOn`, `actorOn(&actLog{})`, `withCatalogue(carefulCatalogue{})` (serves `Smana/ai-native-ref`, `handoff_test.go:378-396`), `withHandoffs(newMemHandoffStore())`, `world(reads).option()`, `fakeIssueStarter`, `fakeHandoffStarts`, `featureDraftBody` (`handoff_draft_test.go:18`). The header `X-Test-Token` sets the principal's `AccessToken` (`ws_test.go:294-295`). Phase 2, Task 4: `fakeProjects`, `projectsOn`, `projectSSO`, `projectOld`, `testProject`, `testMember`, `ssoProjects`, `ssoEnv`; Task 8: `roomIDs`. Factory: `newActEnv(t, objs...) *actEnv`, `actTokens`, `actLogins`, `postAct`, `actRepo`, `env.forge` (`internal/factory/api/acts_test.go:42-333`). Relay: `newHandoffBroker`, `handoffSession` (`internal/maku/start_test.go:21-119`). CLI: `newMakuBroker`, `configured(t, b)` (`internal/app/maku_test.go:63`, `:1384`). |
| Where are the CLI commands? | The known-command list at `internal/app/maku.go:351`; `rooms` at `:406-422`; `status` at `:914-951`; `needs` at `:956-990`; `start` at `:1189-1362`, which plans through `c.Handoff` (`POST /api/handoffs`) and checks through `c.HandoffCheck`. The client's handoff types are at `internal/maku/client.go:819-906`. |
| Where do maku's text views live? | `internal/roomview`: `Overview` (`overview.go:73`), `Card` and its label/value rows in `facts` (`card.go:133`, `:259-330`), the inert helpers `clean`, `escapeTitle`, `link` (`inert.go:45-172`), `writeTable` and `writeColumns` (`overview.go:348-385`). Goldens are under `internal/roomview/testdata/`, rewritten by `-update-golden` (`overview_test.go:24`, `golden` at `:52-69`). |
| How is the skill text pinned? | `internal/maku/skill/skill_test.go`: at most 94 lines (`:265-267`; it has 87), required phrases (`:229-250`), the answer passed as typed (`:274-281`). |
| Does an MCP metric or span take a project value? | No. `mcpCounted` labels `tool` and `outcome` only (`internal/humanapi/mcp.go:440-445`); the span carries the tool's name and the room id from `roomArg` (`:367-369`, `internal/mcpobs/mcpobs.go:154-169`). This plan adds no label. |
| How does the Rooms page mount New task? | `listRooms` builds `newTaskForm(get, knownRepos)` hidden, and the `New task` button toggles it (`web/src/view.ts:429-450`); the page's query is read once into `params` (`:336`). The form posts `{text, repository?}` to `/api/handoffs` (`web/src/newtask.ts:550-565`) and renders the start's answer at `:523-535`. |
| Which query parameter does phase 2 give the room list? | `project=<id>` filters the list (phase 2, Task 13). The prefill therefore uses another name. |
| Which reference rows exist? | `website/content/docs/reference/api.md`: "The planner on `/mcp`" at `:977`, its parts table at `:997-1001`, the refusal table ending at `:1087`, the `/mcp` tool table at `:926-931` (it has no `rooms_list` row). `reference/cli.md`: `status` at `:93`, `rooms` at `:95`, `needs` at `:96`, `start` at `:103`, the relay's `start` at `:224`. |
| Is `.ts` under SPDX? | Yes: `web/src/newtask.ts:1`. |

## Spec deviations (whole plan)

1. **The factory links; it does not file.** The spec says "The factory files each issue as today, then links it". Today the factory files only a sponsored principal's tasks, and a sponsored principal sees no project. The two paths a person uses file with `gh` or with the broker's App. So the issue is filed as today, by whoever files it today, and the factory adds the link through one new route the broker calls. `POST /v1/tasks` and `TaskRequest` are untouched.
2. **One unlisted tool and one route.** `handoff_link` on `/mcp` and `POST /api/handoffs/{id}/links` let the relay and the terminal ask for the link after `gh` filed. `handoff_link` is not listed and the relay refuses a model's direct call, as for `handoff_check`: the spec's "No new tool" holds for what a model sees.
3. **The parser yields a selector, not an id.** A project's id hashes the repository as the factory's config spells it (phase 1's contract), so hashing what a caller typed would miss on case. `projectwire.ParseSelector` returns an id or a repository and a number, and the broker finds the project by comparing the repository as GitHub does.
4. **Three more refusals than the three named.** `project_unavailable` is the transient one: the Project list cannot be read, the write check could not run, the factory is not configured, or the caller carries no token of their own. A spelling that is none of the three is `invalid_arguments`. `project_read_only` is deviation 13's. `project_unknown`, `project_closed` and `project_other_owner` are as specified.
5. **`project_link_failed` is in the start's result.** `handoff` files nothing, so its result only gains `project`. Each filed issue carries `link`: `linked` or `project_link_failed`.
6. **`maku start` gains `--project`.** It plans through `POST /api/handoffs`, the same engine as the tool, so the flag is one field on that request.
7. **The prefill is `/?new=1&into=<id>`.** Phase 2 already reads `project=<id>` as the room list's filter; reusing it would filter the list behind the form.
8. **No caller token, no project.** Under `human.mode local` the local operator has no token of their own, and the factory's route needs a person to check. `project` is refused there with `project_unavailable`.
9. **`maku projects` has a sixth column, ID,** last, as the room list ends with the room id: it is what `--project` takes. `maku status`' Project line is a row of the card's facts, so the `task` tool's text shows it too.
10. **The text room list gains no Project column.** `--project` scopes the list instead. `roomRowOnlyFields` keeps `Project` (phase 2, Task 8) and its comment is reworded.
11. **A repeated link reads as failed.** GitHub refuses an issue that already has a parent. The reader page says to check the umbrella before linking by hand.
12. **Slices are ordered by dependency:** the factory's route first, then the broker. The brief's example had the broker first.
13. **Filing into a project needs write on the umbrella's repository.** The spec asks for "an open project the caller may see". Seeing a project stays read on the umbrella's repository, and is all the pages and the filters ask. Adding to it changes the umbrella issue's sub-issue list, for which GitHub asks triage on the parent's repository; maku's checker knows read and write, and write is the nearest level at or above triage. So the caller must write the umbrella's repository and the member's. An open, visible project the caller cannot write is refused before anything is filed with a new closed code, `project_read_only`, which names the umbrella's repository (the caller reads it already). Unknown and invisible stay `project_unknown`, one answer. The broker asks through `writes()`' rule (`internal/humanapi/access.go:75-94`), which has no admin shortcut: an admin without GitHub write on the umbrella's repository is refused too. The factory asks `actLoginWrites` on both repositories. Why: maku never acts for a person beyond what GitHub lets them do themselves.

**The owner limit.** An umbrella and its members share one GitHub owner until phase 0's probe says otherwise. The rule is one function, `projectwire.SameOwner` (Task 1), called by the broker and by the factory: return `true` there to lift it.

## File Structure

| File | Change | Holds |
|---|---|---|
| `internal/projectwire/selector.go`, `selector_test.go` | create | `Selector`, `ParseSelector`, `ErrSelector`, `MaxSelector`, `SameOwner` |
| `internal/factory/forge/github.go`, `forgetest/fake.go`, `forgetest/fake_test.go` | modify | `IssueID` |
| `internal/factory/api/projects.go`, `projects_test.go` | create | `POST /v1/projects/{project}/members` |
| `internal/factory/api/server.go` | modify | `Server.ProjectForges`, the route |
| `internal/app/factory.go` | modify | the forge lookup |
| `internal/runrequest/projects.go`, `projects_test.go` | create | `Factory.LinkProjectMember`, `ProjectMember` |
| `internal/humanapi/projects.go` | modify | `projectScope` takes the three spellings; `projectNamed` |
| `internal/humanapi/mcp.go`, `mcpread.go`, `inbox.go` | modify | `project` on `rooms_list` and `inbox`; `handoff_link` dispatch |
| `internal/humanapi/handoffproject.go`, `handoffproject_test.go` | create | resolution, refusals, the link, `handoff_link`, `POST /api/handoffs/{id}/links` |
| `internal/humanapi/handoff.go`, `intake.go`, `server.go` | modify | `project` argument, stored id, result fields, the start's links, the field `ProjectLinks`, the route |
| `internal/app/broker.go` | modify | wires `ProjectLinks` |
| `internal/maku/projectlink.go`, `projectlink_test.go` | create | `HandoffProject`, `HandoffLinks`, `stampProjectLinks` |
| `internal/maku/projects.go` | create | `Client.Projects`, `Client.HandoffLink`, `ProjectsFilter` |
| `internal/maku/start.go`, `handoffnext.go`, `mcp.go`, `client.go`, `needs.go` | modify | the relay's link, the argument's help, the client's fields and filters |
| `internal/maku/start_test.go`, `toollist_test.go` | modify | the test broker's `handoff_link`, the refused direct call |
| `internal/maku/skill/maku-handoff/SKILL.md`, `skill/skill_test.go` | modify | one paragraph on `project`, pinned |
| `internal/roomview/projects.go`, `projects_test.go`, `testdata/projects.md`, `testdata/projects.txt` | create | the index as a table |
| `internal/roomview/card.go`, `card_test.go` | modify | the Project row |
| `internal/app/maku.go`, `maku_test.go` | modify | `projects`, `--project`, `start --project`; `makuUsage`, which `maku help` and the completions are read from |
| `web/src/newtask.ts`, `view.ts`, `projects.ts`, `app.css`, `web/test/newtask.test.ts`, `view.test.ts`, `projects.test.ts` | modify | New task into a project |
| `internal/humanapi/ui/dist/` | rebuild | the committed bundle |
| `website/content/docs/reference/api.md` | modify | Task 8: `project` on the tools, the refusals, the link routes |
| `website/content/docs/reference/cli.md` | modify | Task 11: `projects`, `--project` |
| `website/content/docs/use/repositories/projects.md`, `use/interfaces/web-ui.md`, `concepts/projects.md`, `AGENTS.md` | modify | Task 13: reader pages, the package map |

## Slices

| PR | Branch | Tasks | Ships |
|---|---|---|---|
| 1 | `feat/projects-link-route` | 1 to 4 | The selector, the forge read, the factory's link route and the broker's client for it. Nothing calls the route yet. |
| 2 | `feat/projects-handoff` | 5 to 8 | `project` on `rooms_list`, `inbox` and `handoff`; the stored id; the refusals; the web start's links; `handoff_link`. |
| 3 | `feat/projects-cli` | 9 to 11 | The relay's link and help, the skill, `maku projects`, `--project`, the Project line, `maku start --project`. |
| 4 | `feat/projects-web-newtask` | 12 and 13 | New task from the project page; the reader pages. |

Each PR passes `task check` on its own, and they merge in order: PR 2 needs PR 1 (the link route), PR 3 needs PR 2 (the routes the CLI calls), and PR 4 needs PR 2 for the form and PR 3 for the reader pages, which name `maku projects` and `maku start --project` and finish a link in the CLI reference.

---

## PR 1: `feat/projects-link-route`

### Task 1: `projectwire.Selector`

**Files:**
- Create: `internal/projectwire/selector.go`
- Test: `internal/projectwire/selector_test.go`

**Interfaces:**
- Consumes: nothing. `internal/projectwire` imports the standard library only (phase 2, Task 1 pins it with a test).
- Produces: `projectwire.Selector{ID, Repository string; Issue int}`, `ParseSelector(s string) (Selector, error)`, `(Selector).Matches(id, repository string, issue int) bool`, `ErrSelector`, `MaxSelector = 512`, `SameOwner(umbrella, member string) bool`.

- [ ] **Step 1: Write the failing test**

Create `internal/projectwire/selector_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"errors"
	"strings"
	"testing"
)

func TestParseSelector(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want Selector
		bad  bool
	}{
		{"an id", "zrhrt6hq", Selector{ID: "zrhrt6hq"}, false},
		{"an id with spaces around it", "  zrhrt6hq\n", Selector{ID: "zrhrt6hq"}, false},
		{"owner/name#N", "acme/platform#412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"owner/name#N keeps the case it was typed in", "Acme/Platform#412", Selector{Repository: "Acme/Platform", Issue: 412}, false},
		{"the umbrella's URL", "https://github.com/acme/platform/issues/412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"a URL on another host", "https://ghe.example.com/acme/platform/issues/412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"a URL with a fragment and a trailing slash", "https://github.com/acme/platform/issues/412/#issuecomment-1", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"empty", "", Selector{}, true},
		{"an id of the wrong alphabet", "ZRHRT6HQ", Selector{}, true},
		{"an id that is too long", "zrhrt6hqq", Selector{}, true},
		{"issue zero", "acme/platform#0", Selector{}, true},
		{"no number", "acme/platform#", Selector{}, true},
		{"a bare repository", "acme/platform", Selector{}, true},
		{"a pull request URL", "https://github.com/acme/platform/pull/412", Selector{}, true},
		{"http", "http://github.com/acme/platform/issues/412", Selector{}, true},
		{"a URL with credentials", "https://user:pw@github.com/acme/platform/issues/412", Selector{}, true},
		{"a URL with a longer path", "https://github.com/acme/platform/issues/412/events", Selector{}, true},
		{"a title", "SSO for tenants", Selector{}, true},
		{"over the bound", "acme/" + strings.Repeat("a", MaxSelector) + "#1", Selector{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSelector(tc.in)
			if tc.bad {
				if !errors.Is(err, ErrSelector) {
					t.Fatalf("ParseSelector(%q) = %+v, %v, want ErrSelector", tc.in, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParseSelector(%q) = %+v, %v, want %+v", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestSelectorMatches(t *testing.T) {
	for _, tc := range []struct {
		name string
		sel  Selector
		want bool
	}{
		{"its id", Selector{ID: "zrhrt6hq"}, true},
		{"another id", Selector{ID: "aaaaaaaa"}, false},
		{"its umbrella", Selector{Repository: "acme/platform", Issue: 412}, true},
		{"its umbrella in another case", Selector{Repository: "ACME/Platform", Issue: 412}, true},
		{"another issue of the repository", Selector{Repository: "acme/platform", Issue: 413}, false},
		{"another repository", Selector{Repository: "acme/web", Issue: 412}, false},
		{"the zero selector names nothing", Selector{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.sel.Matches("zrhrt6hq", "acme/platform", 412); got != tc.want {
				t.Fatalf("%+v: got %v, want %v", tc.sel, got, tc.want)
			}
		})
	}
}

func TestSameOwner(t *testing.T) {
	for _, tc := range []struct {
		name             string
		umbrella, member string
		want             bool
	}{
		{"one repository", "acme/platform", "acme/platform", true},
		{"two repositories of one owner", "acme/platform", "acme/web", true},
		{"the owner compares as GitHub does", "Acme/platform", "acme/web", true},
		{"another owner", "acme/platform", "other/web", false},
		{"a longer owner with the same prefix", "acme/platform", "acme-labs/web", false},
		{"no slash", "acme", "acme/web", false},
		{"empty", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameOwner(tc.umbrella, tc.member); got != tc.want {
				t.Fatalf("SameOwner(%q, %q) = %v, want %v", tc.umbrella, tc.member, got, tc.want)
			}
		})
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 -run 'TestParseSelector|TestSelectorMatches|TestSameOwner' ./internal/projectwire/`
Expected: FAIL to build, `undefined: ParseSelector`.

- [ ] **Step 3: Write `internal/projectwire/selector.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ErrSelector is a project spelling that is none of the three a caller may use.
var ErrSelector = errors.New("project is an 8-character id, owner/name#N or the umbrella issue's URL")

// MaxSelector bounds a project spelling, in bytes.
const MaxSelector = 512

// Selector names one project as a caller spelled it: by its id, or by its umbrella issue. Exactly
// one of ID and Repository is set. The repository keeps the case it was typed in: a project's id
// hashes the factory's own spelling, so a selector is matched against the projects (Matches),
// never hashed.
type Selector struct {
	ID         string
	Repository string
	Issue      int
}

var (
	selectorID   = regexp.MustCompile(`^[a-z2-7]{8}$`)
	selectorRef  = regexp.MustCompile(`^([A-Za-z0-9-]+/[A-Za-z0-9._-]+)#([1-9][0-9]{0,8})$`)
	selectorPath = regexp.MustCompile(`^/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/([1-9][0-9]{0,8})/?$`)
)

// ParseSelector reads the three spellings of a project: its 8-character id, owner/name#N, or the
// umbrella issue's URL (https, any host, /owner/name/issues/N; a query and a fragment are
// ignored). Anything else is ErrSelector. It reads no project: whether one exists is the
// caller's to find out.
func ParseSelector(s string) (Selector, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > MaxSelector {
		return Selector{}, ErrSelector
	}
	if selectorID.MatchString(s) {
		return Selector{ID: s}, nil
	}
	if m := selectorRef.FindStringSubmatch(s); m != nil {
		return byIssue(m[1], m[2])
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return Selector{}, ErrSelector
	}
	if m := selectorPath.FindStringSubmatch(u.Path); m != nil {
		return byIssue(m[1], m[2])
	}
	return Selector{}, ErrSelector
}

func byIssue(repository, number string) (Selector, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Selector{}, ErrSelector
	}
	return Selector{Repository: repository, Issue: n}, nil
}

// Matches reports whether the selector names the project with this id and this umbrella issue.
// A repository compares as GitHub does, without regard to case.
func (s Selector) Matches(id, repository string, issue int) bool {
	if s.ID != "" {
		return s.ID == id
	}
	return s.Repository != "" && s.Issue == issue && strings.EqualFold(s.Repository, repository)
}

// SameOwner is the limit on a project's members: an umbrella and its members share one GitHub
// owner. The broker and the factory both ask it before an issue is linked, so it is the one
// function to change if GitHub is shown to link sub-issues across owners.
func SameOwner(umbrella, member string) bool {
	a, _, okA := strings.Cut(umbrella, "/")
	b, _, okB := strings.Cut(member, "/")
	return okA && okB && a != "" && strings.EqualFold(a, b)
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `gofmt -l internal/projectwire/ && go test -race -count=1 ./internal/projectwire/`
Expected: no file listed, then `ok`. The package's own import test (phase 2, Task 1) still passes: `net/url`, `regexp` and `strconv` are standard library.

- [ ] **Step 5: Commit**

```bash
git add internal/projectwire
git commit -m "feat(projectwire): parse the three spellings of a project"
```

### Task 2: `forge.IssueID`

**Files:**
- Modify: `internal/factory/forge/github.go` (right after `IssueState`, `:727-741`), `internal/factory/forge/forgetest/fake.go` (right after `FailSubIssues`, `:619-624`)
- Test: `internal/factory/forge/forgetest/fake_test.go`

**Interfaces:**
- Consumes: `(*GitHub).rest.Issues.Get`, `g.mark`, `wrap` (existing).
- Produces: `(*forge.GitHub).IssueID(ctx context.Context, number int) (int64, error)`; `(*forgetest.Fake).IssueID`, recorded in `Calls()` as `issue-id <n>`.

- [ ] **Step 1: Write the failing test**

Append to `internal/factory/forge/forgetest/fake_test.go`:

```go
func TestFakeIssueID(t *testing.T) {
	ctx := t.Context()
	f := NewFake()
	f.SetIssue(forge.Issue{Number: 7, ID: 9007, State: "OPEN"})
	f.SetIssue(forge.Issue{Number: 8, State: "OPEN"}) // read through GraphQL: no numeric id
	for _, tc := range []struct {
		name   string
		number int
		want   int64
		bad    bool
	}{
		{"a stored issue's id", 7, 9007, false},
		{"an issue stored without an id", 8, 0, true},
		{"an issue never stored", 9, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := f.IssueID(ctx, tc.number)
			if (err != nil) != tc.bad || got != tc.want {
				t.Fatalf("IssueID(%d) = %d, %v", tc.number, got, err)
			}
		})
	}
	created, err := f.CreateIssue(ctx, "docs: a", "body", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.IssueID(ctx, created.Number); err != nil || got != created.ID {
		t.Fatalf("a created issue's id = %d, %v, want %d", got, err, created.ID)
	}
	if calls := f.Calls(); !slices.Contains(calls, "issue-id 7") {
		t.Fatalf("calls = %v", calls)
	}
}
```

Add `"slices"` to that file's imports if it is not there.

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 -run TestFakeIssueID ./internal/factory/forge/forgetest/`
Expected: FAIL to build, `f.IssueID undefined`.

- [ ] **Step 3: Add the method to the fake and to the adapter**

In `internal/factory/forge/forgetest/fake.go`, right after `FailSubIssues`:

```go
// IssueID implements the forge's IssueID: the stored issue's numeric id, recorded in Calls as
// "issue-id <n>". An issue never stored, or stored without an id, is an error.
func (f *Fake) IssueID(_ context.Context, n int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("issue-id %d", n))
	if i, ok := f.issues[n]; ok && i.ID != 0 {
		return i.ID, nil
	}
	return 0, fmt.Errorf("issue %d: no numeric id", n)
}
```

In `internal/factory/forge/github.go`, right after `IssueState`:

```go
// IssueID is issue number's numeric id, which the sub-issues API takes (AddSubIssue): one REST
// read. An issue that is gone, or one GitHub answers without an id, is an error.
func (g *GitHub) IssueID(ctx context.Context, number int) (int64, error) {
	iss, _, err := g.rest.Issues.Get(ctx, g.owner, g.name, number)
	g.mark(err)
	if err != nil {
		return 0, wrap("read an issue's id", err)
	}
	if iss.GetID() == 0 {
		return 0, fmt.Errorf("forge: read an issue's id: issue %d has none", number)
	}
	return iss.GetID(), nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `gofmt -l internal/factory/forge/ && go build ./... && go test -race -count=1 ./internal/factory/forge/forgetest/`
Expected: no file listed, then `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): read an issue's numeric id by number"
```

### Task 3: the factory's link route

**Files:**
- Create: `internal/factory/api/projects.go`
- Test: `internal/factory/api/projects_test.go`
- Modify: `internal/factory/api/server.go` (the `Server` struct after `Forges`, `:127`; `Handler` after `CancelRoute`, `:278`), `internal/app/factory.go` (the `api.Server` literal, after `Forges:`, `:697-703`)

**Interfaces:**
- Consumes: `factoryv1.Project`, `factoryv1.ProjectOpen`, `config.Config.Projects.Enabled()` (phase 1's contract); `projectwire.SameOwner` (Task 1); `forge.IssueID` (Task 2), `AddSubIssue`; `coordinationCaller`, `decodeStrict`, `linkedLogin`, `actLoginWrites`, `failAct`, `reads`, `reply`, `refuse`, `gate` (existing).
- Produces: `api.ProjectMemberRoute = "POST /v1/projects/{project}/members"`; `api.ProjectMemberRequest{UmbrellaRepository string; UmbrellaIssue int; Repository string; Issue int}` (JSON `umbrellaRepository`, `umbrellaIssue`, `repository`, `issue`); `api.ProjectMemberResult{Result string}`; `api.ProjectMemberLinked = "linked"`; `api.SubIssueForge` (interface: `IssueID`, `AddSubIssue`); `Server.ProjectForges func(repository string) SubIssueForge`. Refusals, as `{"error": code}`: `human_only` 403, `bad_json` 400, `bad_member` 400, `project_unknown` 404, `project_mismatch` 409, `project_closed` 409, `project_other_owner` 403, `repository_not_allowed` 403, `repository_not_owned` 403, `not_linked` 403, `project_read_only` 403, `no_write` 403, `access_unverified` 503, `projects_unavailable` 503, `forge_unavailable` 503, `link_failed` 502. With `projects.label` unset the route is a `404`.

The route trusts nothing the broker sends but the two issue references: the `Project` object is read by id from the factory's namespace and is the truth. A caller who cannot read the umbrella's repository gets the answer of a project that does not exist, before any other check speaks. Reading is seeing, not adding: the caller must also write the umbrella's repository (`project_read_only` otherwise) and the member's (`no_write`), both asked through `actLoginWrites` for their linked GitHub login, since the factory's App must not add a sub-issue for a person who could not add it on GitHub. A project past the 20-project bound (`Synced=False`, reason `over_limit`) is an open project like any other here: only `status.state` is read.

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/api/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

const (
	linkOpen   = "k3f7a2qz" // open, its umbrella actRepo#412
	linkClosed = "m4g7b3ra" // closed, its umbrella actRepo#300
	linkFar    = "n5h7c4sb" // open, its umbrella Other/x#5
	linkMember = "Smana/web"
)

// linkAccess reads by principal and repository; nobody writes through it (Writers decides).
type linkAccess map[string]bool

func (linkAccess) CanWrite(context.Context, authn.Principal, string) (bool, error) { return false, nil }

func (a linkAccess) CanRead(_ context.Context, p authn.Principal, repository string) (bool, error) {
	return a[p.ID+"|"+repository], nil
}

func linkProject(id, repo string, issue int32, state string) *factoryv1.Project {
	return &factoryv1.Project{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: "agent-system"},
		Spec:   factoryv1.ProjectSpec{Repository: repo, Issue: issue},
		Status: factoryv1.ProjectStatus{State: state}}
}

// linkEnv serves three projects, and Smana/web beside actRepo. "dev" reads both umbrellas and
// writes every repository; "outsider" writes but reads no umbrella; "reader" reads the umbrella
// and writes the member's repository only; "nowrite" reads and writes the umbrella's repository
// and not the member's.
func linkEnv(t *testing.T) (env *actEnv, umbrella, member *forgetest.Fake) {
	t.Helper()
	env = newActEnv(t,
		linkProject(linkOpen, actRepo, 412, factoryv1.ProjectOpen),
		linkProject(linkClosed, actRepo, 300, factoryv1.ProjectClosed),
		linkProject(linkFar, "Other/x", 5, factoryv1.ProjectOpen))
	cfg := env.srv.Cfg.(*config.Config)
	cfg.Projects = config.Projects{Label: "maku/project"}
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: linkMember})
	env.srv.Auth = actTokens{
		"dev":      {Kind: envelope.ActorHuman, ID: "human:5", Sub: "zsub-contrib"},
		"outsider": {Kind: envelope.ActorHuman, ID: "human:6", Sub: "zsub-smana"},
		"nowrite":  {Kind: envelope.ActorHuman, ID: "human:7", Sub: "zsub-nowrite"},
		"reader":   {Kind: envelope.ActorHuman, ID: "human:8", Sub: "zsub-reader"},
		"slack":    {Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "slack"},
	}
	env.srv.Logins = actLogins{"zsub-contrib": "contributor", "zsub-smana": "Smana", "zsub-nowrite": "nowrite", "zsub-reader": "reader"}
	env.srv.Access = linkAccess{
		"human:5|" + actRepo: true, "human:5|Other/x": true,
		"human:7|" + actRepo: true,
		"human:8|" + actRepo: true,
	}
	// Who writes which repository, by GitHub login: newActEnv's own Writers ignores the repository.
	writes := map[string]bool{}
	for _, k := range []string{
		"contributor|" + actRepo, "contributor|" + linkMember, "contributor|Other/x",
		"Smana|" + actRepo, "Smana|" + linkMember,
		"nowrite|" + actRepo,
		"reader|" + linkMember,
	} {
		writes[strings.ToLower(k)] = true
	}
	env.srv.Writers = func(_ context.Context, repository, login string) (bool, error) {
		return writes[strings.ToLower(login+"|"+repository)], nil
	}
	umbrella, member = forgetest.NewFake(), forgetest.NewFake()
	member.SetIssue(forge.Issue{Number: 7, ID: 9007, State: "OPEN"})
	env.srv.ProjectForges = func(repo string) api.SubIssueForge {
		switch {
		case strings.EqualFold(repo, actRepo):
			return umbrella
		case strings.EqualFold(repo, linkMember):
			return member
		}
		return nil // a nil interface, as the wiring returns
	}
	return env, umbrella, member
}

func linkBody(umbrella string, umbrellaIssue int, repo string, issue int) string {
	return `{"umbrellaRepository":"` + umbrella + `","umbrellaIssue":` + strconv.Itoa(umbrellaIssue) +
		`,"repository":"` + repo + `","issue":` + strconv.Itoa(issue) + `}`
}

func TestLinkProjectMember(t *testing.T) {
	ok := linkBody(actRepo, 412, linkMember, 7)
	for _, tc := range []struct {
		name     string
		token    string
		project  string
		body     string
		arrange  func(env *actEnv, umbrella *forgetest.Fake)
		wantCode int
		want     string // the body's result or error code
		asked    bool   // the umbrella's forge was asked for the link
	}{
		{name: "links through the umbrella's forge with the member's numeric id", token: "dev", project: linkOpen, body: ok,
			wantCode: http.StatusOK, want: `"result":"linked"`, asked: true},
		{name: "the repository compares as GitHub does", token: "dev", project: linkOpen,
			body: linkBody(strings.ToLower(actRepo), 412, "smana/WEB", 7), wantCode: http.StatusOK, want: `"result":"linked"`, asked: true},
		{name: "projects off is a 404, objects left in the cluster or not", token: "dev", project: linkOpen, body: ok,
			arrange:  func(env *actEnv, _ *forgetest.Fake) { env.srv.Cfg.(*config.Config).Projects = config.Projects{} },
			wantCode: http.StatusNotFound, want: "404 page not found"},
		{name: "a project that does not exist", token: "dev", project: "aaaaaaaa", body: ok,
			wantCode: http.StatusNotFound, want: `"error":"project_unknown"`},
		{name: "a project whose umbrella the caller cannot read answers as one that does not exist", token: "outsider", project: linkOpen, body: ok,
			wantCode: http.StatusNotFound, want: `"error":"project_unknown"`},
		{name: "the umbrella the broker sent is not the object's", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 413, linkMember, 7), wantCode: http.StatusConflict, want: `"error":"project_mismatch"`},
		{name: "a closed project", token: "dev", project: linkClosed,
			body: linkBody(actRepo, 300, linkMember, 7), wantCode: http.StatusConflict, want: `"error":"project_closed"`},
		{name: "a member of another owner", token: "dev", project: linkFar,
			body: linkBody("Other/x", 5, linkMember, 7), wantCode: http.StatusForbidden, want: `"error":"project_other_owner"`},
		{name: "a member repository the factory does not serve", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, "Smana/unserved", 7), wantCode: http.StatusForbidden, want: `"error":"repository_not_allowed"`},
		{name: "a caller who reads the umbrella's repository and cannot write it adds nothing", token: "reader", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"project_read_only"`},
		{name: "a caller who does not write the member's repository", token: "nowrite", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"no_write"`},
		{name: "a sponsored principal", token: "slack", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"human_only"`},
		{name: "no token", token: "", project: linkOpen, body: ok,
			wantCode: http.StatusUnauthorized, want: `"error":"unauthenticated"`},
		{name: "an id that is none", token: "dev", project: "NOPE", body: ok,
			wantCode: http.StatusBadRequest, want: `"error":"bad_member"`},
		{name: "an issue number that is none", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, linkMember, 0), wantCode: http.StatusBadRequest, want: `"error":"bad_member"`},
		{name: "an unknown field", token: "dev", project: linkOpen, body: `{"title":"x"}`,
			wantCode: http.StatusBadRequest, want: `"error":"bad_json"`},
		{name: "a member issue GitHub does not know", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, linkMember, 8), wantCode: http.StatusBadGateway, want: `"error":"link_failed"`},
		{name: "GitHub refuses the link", token: "dev", project: linkOpen, body: ok,
			arrange:  func(_ *actEnv, umbrella *forgetest.Fake) { umbrella.FailSubIssues(errors.New("422 already has a parent")) },
			wantCode: http.StatusBadGateway, want: `"error":"link_failed"`, asked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, umbrella, _ := linkEnv(t)
			if tc.arrange != nil {
				tc.arrange(env, umbrella)
			}
			rec := postAct(t, env.srv, tc.token, "/v1/projects/"+tc.project+"/members", tc.body)
			if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.wantCode, tc.want)
			}
			if got := slices.Contains(umbrella.Calls(), "sub-issue 412 9007"); got != tc.asked {
				t.Fatalf("umbrella calls = %v, want the link asked = %v", umbrella.Calls(), tc.asked)
			}
		})
	}
}

// The unknown project and the invisible one are one answer, byte for byte.
func TestLinkProjectMemberDoesNotTellAProjectExists(t *testing.T) {
	env, _, _ := linkEnv(t)
	body := linkBody(actRepo, 412, linkMember, 7)
	unknown := postAct(t, env.srv, "outsider", "/v1/projects/aaaaaaaa/members", body)
	invisible := postAct(t, env.srv, "outsider", "/v1/projects/"+linkOpen+"/members", body)
	closedInvisible := postAct(t, env.srv, "outsider", "/v1/projects/"+linkClosed+"/members", linkBody(actRepo, 300, linkMember, 7))
	if unknown.Code != invisible.Code || unknown.Body.String() != invisible.Body.String() ||
		unknown.Code != closedInvisible.Code || unknown.Body.String() != closedInvisible.Body.String() {
		t.Fatalf("unknown %d %q, invisible %d %q, closed and invisible %d %q", unknown.Code, unknown.Body.String(),
			invisible.Code, invisible.Body.String(), closedInvisible.Code, closedInvisible.Body.String())
	}
}

// With no forge for the umbrella's repository nothing is linked, and the route says so.
func TestLinkProjectMemberNeedsBothForges(t *testing.T) {
	env, _, member := linkEnv(t)
	env.srv.ProjectForges = func(repo string) api.SubIssueForge {
		if strings.EqualFold(repo, linkMember) {
			return member
		}
		return nil
	}
	rec := postAct(t, env.srv, "dev", "/v1/projects/"+linkOpen+"/members", linkBody(actRepo, 412, linkMember, 7))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"error":"forge_unavailable"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestLinkProjectMember' ./internal/factory/api/`
Expected: FAIL to build, `undefined: api.SubIssueForge` and `env.srv.ProjectForges undefined`.

- [ ] **Step 3: Write `internal/factory/api/projects.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
)

// ProjectMemberRoute shows one filed issue under a project's umbrella issue, as a GitHub
// sub-issue (Projects, phase 3). The broker calls it with the person's own token after their
// handoff's issue is filed, by their gh or by the broker's App: the factory files nothing here.
// It is a 404 while projects.label is unset, whatever Project objects are left in the cluster.
const ProjectMemberRoute = "POST /v1/projects/{project}/members"

// ProjectMemberRequest names the umbrella as the broker read it and the issue to put under it.
// The umbrella is checked against the Project object, which is the truth.
type ProjectMemberRequest struct {
	UmbrellaRepository string `json:"umbrellaRepository"`
	UmbrellaIssue      int    `json:"umbrellaIssue"`
	Repository         string `json:"repository"`
	Issue              int    `json:"issue"`
}

// ProjectMemberResult is the route's one success.
type ProjectMemberResult struct {
	Result string `json:"result"`
}

// ProjectMemberLinked is ProjectMemberResult's result: the issue is a sub-issue of the umbrella.
const ProjectMemberLinked = "linked"

// SubIssueForge is what the route asks of one repository's forge: the member's numeric id on the
// member's repository, and the link on the umbrella's. *forge.GitHub implements it.
type SubIssueForge interface {
	IssueID(ctx context.Context, number int) (int64, error)
	AddSubIssue(ctx context.Context, parent int, childID int64) error
}

// reasonProjectUnknown is one answer for a project that does not exist and for one whose
// umbrella the caller cannot read, so neither tells that a project exists.
const reasonProjectUnknown = "project_unknown"

// projectLinkWait bounds the two GitHub calls of one link. They outlive the request: a broker
// that gave up must not leave a member half linked.
const projectLinkWait = 30 * time.Second

var projectRepository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// linkProjectMember links in.Repository#in.Issue under the project's umbrella. The caller is a
// human who writes the umbrella's repository and the member's, checked here again: the broker
// asserts nothing. Reading the umbrella's repository is what shows the project, and a caller
// without it gets the answer of a project that does not exist; writing it is what adds to the
// project, since GitHub asks for triage on the parent's repository and write is the nearest
// level the check knows at or above it. The App never links for a person who could not. The Project is read live by id; it must be open, be the umbrella the
// broker named, and share its owner with the member (projectwire.SameOwner).
func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, ok := s.coordinationCaller(w, r)
	if !ok {
		return
	}
	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
		refuse(w, http.StatusForbidden, "human_only")
		return
	}
	var in ProjectMemberRequest
	if !decodeStrict(w, r, &in) {
		return
	}
	id := r.PathValue("project")
	if !envelope.ValidID(id) || !projectRepository.MatchString(in.UmbrellaRepository) ||
		!projectRepository.MatchString(in.Repository) || in.UmbrellaIssue <= 0 || in.Issue <= 0 {
		refuse(w, http.StatusBadRequest, "bad_member")
		return
	}
	ctx := r.Context()
	var project factoryv1.Project
	err := s.Rooms.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &project)
	switch {
	case apierrors.IsNotFound(err):
		refuse(w, http.StatusNotFound, reasonProjectUnknown)
		return
	case err != nil:
		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
		return
	}
	// Before anything about the project is told. A check that could not run hides it too.
	if reads, err := s.reads(ctx, p, project.Spec.Repository); err != nil || !reads {
		refuse(w, http.StatusNotFound, reasonProjectUnknown)
		return
	}
	switch {
	case !strings.EqualFold(project.Spec.Repository, in.UmbrellaRepository) || int(project.Spec.Issue) != in.UmbrellaIssue:
		refuse(w, http.StatusConflict, "project_mismatch")
		return
	case project.Status.State != factoryv1.ProjectOpen:
		refuse(w, http.StatusConflict, "project_closed")
		return
	case !projectwire.SameOwner(project.Spec.Repository, in.Repository):
		refuse(w, http.StatusForbidden, "project_other_owner")
		return
	case cfg.RepositoryFor(in.Repository) == nil:
		refuse(w, http.StatusForbidden, "repository_not_allowed")
		return
	case s.Owned == nil || !s.Owned(in.Repository): // v2 D7: another factory's, or nobody's
		refuse(w, http.StatusForbidden, "repository_not_owned")
		return
	}
	// Adding to the project: write on the umbrella's repository, then on the member's, each for
	// the caller's own login on that repository's connection.
	for _, check := range []struct{ repository, refusal string }{
		{project.Spec.Repository, "project_read_only"},
		{in.Repository, "no_write"},
	} {
		login, code, reason := s.linkedLogin(ctx, p, check.repository)
		if reason != "" {
			refuse(w, code, reason)
			return
		}
		writes, err := s.actLoginWrites(ctx, check.repository, login)
		if err != nil {
			s.failAct(ctx, w, p.ID, "access_unverified", err)
			return
		}
		if !writes {
			refuse(w, http.StatusForbidden, check.refusal)
			return
		}
	}
	var umbrella, member SubIssueForge
	if s.ProjectForges != nil {
		umbrella, member = s.ProjectForges(project.Spec.Repository), s.ProjectForges(in.Repository)
	}
	if umbrella == nil || member == nil {
		refuse(w, http.StatusServiceUnavailable, "forge_unavailable")
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), projectLinkWait)
	defer cancel()
	// Ids and a step only: never the issue's title or body.
	failed := func(step string, err error) {
		s.log().WarnContext(ctx, "project link failed", "project", id, "repository", in.Repository,
			"issue", in.Issue, "step", step, "error", err)
		refuse(w, http.StatusBadGateway, "link_failed")
	}
	memberID, err := member.IssueID(fctx, in.Issue)
	if err != nil {
		failed("issue_id", err)
		return
	}
	if err := umbrella.AddSubIssue(fctx, int(project.Spec.Issue), memberID); err != nil {
		failed("add_sub_issue", err)
		return
	}
	s.log().InfoContext(ctx, "project member linked", "project", id, "repository", in.Repository, "issue", in.Issue)
	reply(w, http.StatusOK, ProjectMemberResult{Result: ProjectMemberLinked})
}
```

- [ ] **Step 4: Add the field and the route**

In `internal/factory/api/server.go`, in the `Server` struct, right after the `Forges func(repository string) IssueFiler` field:

```go
	// ProjectForges is one repository's forge for the project link route: the member's numeric id
	// is read on the member's repository, the sub-issue is added on the umbrella's. nil, or a nil
	// forge for either repository, links nothing (forge_unavailable).
	ProjectForges func(repository string) SubIssueForge
```

In `Handler`, right after the line `mux.HandleFunc(CancelRoute, s.cancelTask)`:

```go
	// Projects, phase 3: a 404 while projects.label is unset, evaluated per request, so a label
	// turned off refuses at once even though its Project objects are still in the cluster.
	mux.HandleFunc(ProjectMemberRoute, gate(func(c *config.Config) bool { return c.Projects.Enabled() }, s.linkProjectMember))
```

In `internal/app/factory.go`, in the `&api.Server{...}` literal, right after the `Forges: func(repo string) api.IssueFiler { ... },` field:

```go
		ProjectForges: func(repo string) api.SubIssueForge {
			c, ok := conns.get(repo)
			if !ok || c.gh == nil {
				return nil // a nil interface, never a typed-nil *forge.GitHub (C24)
			}
			return c.gh
		},
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/factory/api/ internal/app/ && go build ./... && go test -race -count=1 -run 'TestLinkProjectMember|TestCancel' ./internal/factory/api/`
Expected: no file listed, then `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/api internal/app/factory.go
git commit -m "feat(factory): link a filed issue under a project's umbrella"
```

### Task 4: the broker's client for the link route

**Files:**
- Create: `internal/runrequest/projects.go`
- Test: `internal/runrequest/projects_test.go`

**Interfaces:**
- Consumes: `Factory.call`, `ErrForbidden`, `ErrRefused` (`internal/runrequest/coordination.go:80-123`, `tasks.go:53-60`); the route of Task 3.
- Produces: `runrequest.ProjectMember{Project, UmbrellaRepository string; UmbrellaIssue int; Repository string; Issue int}`; `(Factory).LinkProjectMember(ctx context.Context, accessToken string, m ProjectMember) error`.

- [ ] **Step 1: Write the failing test**

Create `internal/runrequest/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLinkProjectMemberForwardsTheCallersToken(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		switch {
		case strings.Contains(string(body), `"issue":8`):
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"link_failed"}`))
		case strings.Contains(string(body), `"issue":9`):
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"see https://evil.example now"}`))
		case strings.Contains(string(body), `"issue":10`):
			_, _ = w.Write([]byte(`{"result":"queued"}`))
		default:
			_, _ = w.Write([]byte(`{"result":"linked"}`))
		}
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	m := ProjectMember{Project: "k3f7a2qz", UmbrellaRepository: "acme/platform", UmbrellaIssue: 412, Repository: "acme/web", Issue: 7}

	if err := f.LinkProjectMember(t.Context(), "", m); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	if len(seen) != 0 {
		t.Fatalf("a call without a token reached the factory: %v", seen)
	}
	if err := f.LinkProjectMember(t.Context(), "tok", m); err != nil {
		t.Fatal(err)
	}
	want := `POST /v1/projects/k3f7a2qz/members Bearer tok {"umbrellaRepository":"acme/platform","umbrellaIssue":412,"repository":"acme/web","issue":7}`
	if seen[0] != want {
		t.Fatalf("sent %s\nwant %s", seen[0], want)
	}
	var ref ErrRefused
	m.Issue = 8
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "link_failed" || ref.Status != http.StatusBadGateway {
		t.Fatalf("a failed link: %v", err)
	}
	m.Issue = 9
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "refused" {
		t.Fatalf("free text passed through: %v", err)
	}
	m.Issue = 10
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "refused" {
		t.Fatalf("a 200 that is not linked: %v", err)
	}
	m.Project = "../x"
	if err := f.LinkProjectMember(t.Context(), "tok", m); err == nil {
		t.Fatal("a hostile project id reached a URL")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 -run TestLinkProjectMember ./internal/runrequest/`
Expected: FAIL to build, `undefined: ProjectMember`.

- [ ] **Step 3: Write `internal/runrequest/projects.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
)

// ProjectMember is one filed issue to show under a project's umbrella issue: the project's id,
// the umbrella as the broker read it, and the issue.
type ProjectMember struct {
	Project            string
	UmbrellaRepository string
	UmbrellaIssue      int
	Repository         string
	Issue              int
}

// LinkProjectMember is POST /v1/projects/{project}/members with the caller's own token: the
// factory checks the caller and the project again, then links the issue under the umbrella as a
// GitHub sub-issue. Any answer but "linked" is an error; a refusal is an ErrRefused whose reason
// is one of the route's codes, or "refused".
func (f Factory) LinkProjectMember(ctx context.Context, accessToken string, m ProjectMember) error {
	if accessToken == "" { // never an unauthenticated or asserted request (C4)
		return ErrForbidden
	}
	if !envelope.ValidID(m.Project) {
		return fmt.Errorf("runrequest: %q is no project id", m.Project)
	}
	body, err := json.Marshal(struct {
		UmbrellaRepository string `json:"umbrellaRepository"`
		UmbrellaIssue      int    `json:"umbrellaIssue"`
		Repository         string `json:"repository"`
		Issue              int    `json:"issue"`
	}{m.UmbrellaRepository, m.UmbrellaIssue, m.Repository, m.Issue})
	if err != nil {
		return fmt.Errorf("runrequest: %w", err)
	}
	var out struct {
		Result string `json:"result"`
	}
	if err := f.call(ctx, http.MethodPost, accessToken, "/v1/projects/"+m.Project+"/members", bytes.NewReader(body), &out); err != nil {
		return err
	}
	if out.Result != "linked" {
		return ErrRefused{Status: http.StatusOK, Reason: "refused"}
	}
	return nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `gofmt -l internal/runrequest/ && go test -race -count=1 ./internal/runrequest/`
Expected: no file listed, then `ok`.

- [ ] **Step 5: Run the gate and open PR 1**

Run: `task check`
Expected: exit 0.

```bash
git add internal/runrequest
git commit -m "feat(runrequest): call the factory's project link route"
git push -u origin feat/projects-link-route
gh pr create --title "feat(factory): link a filed issue under a project's umbrella" --body "$(cat <<'EOF'
## What

Phase 3 of Projects, slice 1 of 4. Nothing calls the new route yet.

- `projectwire.ParseSelector`: a project's id, `owner/name#N` or the umbrella issue's URL.
- `forge.IssueID`: an issue's numeric id by number, which the sub-issues API takes.
- `POST /v1/projects/{project}/members` on the factory: re-reads the `Project`, checks the caller
  (a human who writes the umbrella's repository and the member's; one who only reads the
  umbrella's is `project_read_only`, one who cannot read it `project_unknown`), then links the issue
  under the umbrella through the umbrella repository's forge.
- `runrequest.Factory.LinkProjectMember`: the broker's client for it, with the caller's own token.

## How it is gated

The route is a `404` while `projects.label` is unset, evaluated per request.

## Testing

`task check`
EOF
)"
```

---

## PR 2: `feat/projects-handoff`

### Task 5: `project` on `rooms_list` and `inbox`, in three spellings

**Files:**
- Modify: `internal/humanapi/projects.go` (`projectScope`, phase 2, Task 8), `internal/humanapi/mcpread.go` (`listArgs` `:32-37`, `roomsList` `:58-63`), `internal/humanapi/mcp.go` (the `rooms_list` entry, `:116-122`), `internal/humanapi/inbox.go` (`needsArgs` `:23-27`, `inboxInputSchema` `:34`, `inboxTool` `:51-106`), `internal/humanapi/mcprow_test.go` (a comment)
- Test: `internal/humanapi/projects_test.go`

**Interfaces:**
- Consumes: `projectwire.ParseSelector`, `Selector.Matches` (Task 1); `projectScope`, `roomFilter.project` (phase 2, Task 8); `needsFilter.project` (phase 2, Task 9); the test helpers `ssoEnv`, `ssoProjects`, `projectSSO`, `testProject`, `testMember`, `fakeProjects`, `projectsOn` (phase 2, Task 4), `roomIDs` (phase 2, Task 8), `rowsFor`, `needsOn`, `needsWorld`, `needKeysOf`, `splitRoom`, `call`, `viaRoomctl`, `mcpOn` (existing).
- Produces: `project` on `rooms_list` and `inbox`; `GET /api/rooms?project=` and `GET /api/needs?project=` take an id, `owner/name#N` or the umbrella's URL; unexported `projectSpelled(s string) bool`.

No metric and no span gains a label: `mcpCounted` counts by tool and outcome, and `roomArg` reads the `room` argument only.

- [ ] **Step 1: Write the failing tests**

Append to `internal/humanapi/projects_test.go` (add `"net/url"` to its imports):

```go
func TestRoomsProjectFilterTakesTheThreeSpellings(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	for _, tc := range []struct {
		name    string
		spelled string
		want    []string
	}{
		{"the id", projectSSO, []string{roomID, roomB}},
		{"owner/name#N", "Smana/a#412", []string{roomID, roomB}},
		{"owner/name#N in another case", "smana/A#412", []string{roomID, roomB}},
		{"the umbrella's URL", "https://github.com/Smana/a/issues/412", []string{roomID, roomB}},
		{"another issue of the repository", "Smana/a#413", []string{}},
		{"a spelling that is none names no room", "SSO for tenants", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := rowsFor(t, e, "?project="+url.QueryEscape(tc.spelled), admin("boss"))
			if got := roomIDs(rows); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRoomsListToolFiltersByProject(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	ids := func(t *testing.T, got toolCall) []string {
		t.Helper()
		var res struct {
			Rooms []roomRow `json:"rooms"`
		}
		if got.isError || json.Unmarshal(got.structured, &res) != nil {
			t.Fatalf("rooms_list: %s", got.text)
		}
		return roomIDs(res.Rooms)
	}
	boss := viaRoomctl("boss", "X-Test-Admin", "1")
	for _, tc := range []struct {
		name string
		h    http.Header
		args map[string]any
		want []string
	}{
		{"no project: every room", boss, map[string]any{}, []string{roomID, roomB, roomC}},
		{"a project by id", boss, map[string]any{"project": projectSSO}, []string{roomID, roomB}},
		{"a project by its umbrella", boss, map[string]any{"project": "Smana/a#412"}, []string{roomID, roomB}},
		{"only the members the caller reads", viaRoomctl("dev1"), map[string]any{"project": projectSSO}, []string{roomID}},
		{"a project the caller may not see lists nothing", viaRoomctl("dev2"), map[string]any{"project": projectSSO}, []string{}},
		{"an unknown project lists nothing", boss, map[string]any{"project": "aaaaaaaa"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ids(t, call(t, e, tc.h, "rooms_list", tc.args)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	bad := call(t, e, boss, "rooms_list", map[string]any{"project": "SSO for tenants"})
	if !bad.isError || !strings.HasPrefix(bad.text, "invalid_arguments:") {
		t.Fatalf("a spelling that is none: %+v", bad)
	}
}

func TestInboxToolFiltersByProject(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom))}}
	e := setup(t, mcpOn, needsOn, needsWorld(t, nil), projectsOn(f))
	dev := viaRoomctl("dev", "X-Test-Admin", "1")
	for _, tc := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"no project: every room's needs", map[string]any{}, []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}},
		{"a project by id", map[string]any{"project": projectSSO}, []string{"26zfnuxm/plan_confirmation/2238"}},
		{"a project by its umbrella's URL", map[string]any{"project": "https://github.com/Smana/a/issues/412"}, []string{"26zfnuxm/plan_confirmation/2238"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call(t, e, dev, "inbox", tc.args)
			if got.isError {
				t.Fatalf("inbox: %s", got.text)
			}
			if keys := needKeysOf(t, got); !slices.Equal(keys, tc.want) {
				t.Fatalf("got %v, want %v", keys, tc.want)
			}
		})
	}
	bad := call(t, e, dev, "inbox", map[string]any{"project": "SSO for tenants"})
	if !bad.isError || !strings.HasPrefix(bad.text, "invalid_arguments:") {
		t.Fatalf("a spelling that is none: %+v", bad)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestRoomsProjectFilterTakesTheThreeSpellings|TestRoomsListToolFiltersByProject|TestInboxToolFiltersByProject' ./internal/humanapi/`
Expected: FAIL. The first test lists nothing for `Smana/a#412`; the two tool tests fail with `invalid_arguments` on the unknown field `project`.

- [ ] **Step 3: Match a project by any of its spellings**

In `internal/humanapi/projects.go`, in `projectScope`, replace the loop

```go
	for i := range all {
		if project == "" || all[i].Name != project {
			continue
		}
```

with

```go
	// project is an id, owner/name#N or the umbrella's URL. A spelling that is none names no room.
	sel, selErr := projectwire.ParseSelector(project)
	for i := range all {
		if project == "" || selErr != nil || !sel.Matches(all[i].Name, all[i].Spec.Repository, int(all[i].Spec.Issue)) {
			continue
		}
```

and append to the same file:

```go
// projectSpelled is whether s is empty or one of a project's three spellings.
func projectSpelled(s string) bool {
	if s == "" {
		return true
	}
	_, err := projectwire.ParseSelector(s)
	return err == nil
}
```

- [ ] **Step 4: Take `project` on the two tools**

In `internal/humanapi/mcpread.go`, add a field at the end of `listArgs`:

```go
		Project string `json:"project"`
```

and replace the first lines of `roomsList`, through the `roomRows` call, with:

```go
	var a listArgs
	if mcpwire.DecodeArgs(args, &a) != nil || (a.Repo != "" && !repositoryRE.MatchString(a.Repo)) || !projectSpelled(a.Project) {
		return nil, toolError("invalid_arguments: repo is owner/name; project is a project's id, owner/name#N or its umbrella issue's URL; " +
			"mine, needsMe and all are booleans")
	}
	rows, access, err := s.roomRows(ctx, p, &roomFilter{repo: a.Repo, mine: a.Mine, needsMe: a.NeedsMe, project: a.Project})
```

In `internal/humanapi/mcp.go`, in the `rooms_list` entry, replace the description line

```go
				"Filters: repo (owner/name), mine (tasks of issues you filed or labelled, PRs you authored or review), needsMe. " +
```

with

```go
				"Filters: repo (owner/name), project (a project's id, owner/name#N or its umbrella issue's URL: the rooms of its issues), " +
				"mine (tasks of issues you filed or labelled, PRs you authored or review), needsMe. " +
```

and in its `schema`, insert after `"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},`:

```
"project":{"type":"string","minLength":1,"maxLength":512},
```

In `internal/humanapi/inbox.go`, add a field at the end of `needsArgs`:

```go
	Project string `json:"project"`
```

in `inboxInputSchema`, insert before the final `}}` (after the `repo` property):

```
,"project":{"type":"string","minLength":1,"maxLength":512}
```

and in `inboxTool` replace the `bad` message and the argument check with:

```go
	bad := toolError("invalid_arguments: since is an RFC 3339 instant, as the answer's cursor is, and never in the future; " +
		"room is a room id; repo is owner/name; project is a project's id, owner/name#N or its umbrella issue's URL")
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, bad
	}
	if (a.Room != "" && !envelope.ValidID(a.Room)) || (a.Repo != "" && !repositoryRE.MatchString(a.Repo)) || !projectSpelled(a.Project) {
		return nil, bad
	}
```

then pass the project to both reads of that function:

```go
		items, unread, restricted, access, err := s.needsScan(ctx, p, needsFilter{room: a.Room, repo: a.Repo, project: a.Project, roomScoped: p.Sponsored})
```

```go
	rows, access, err := s.roomRows(ctx, p, &roomFilter{repo: a.Repo, mine: true, project: a.Project})
```

In `internal/humanapi/mcprow_test.go`, `Project` stays in `roomRowOnlyFields`. Replace the sentence phase 2 wrote above it ("the text view does not show the project yet") with:

```go
// Project is JSON-only by design: a list scoped to one project (rooms_list {project}) does not
// repeat it on every line, and the unscoped table stays as wide as it was.
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ && go test -race -count=1 -run 'TestRooms|TestInbox|TestNeeds|TestMCP|TestViewRow' ./internal/humanapi/`
Expected: no file listed, then `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi
git commit -m "feat(humanapi): filter rooms_list and inbox by project"
```

### Task 6: `handoff` resolves its project

**Files:**
- Create: `internal/humanapi/handoffproject.go`
- Test: `internal/humanapi/handoffproject_test.go`
- Modify: `internal/humanapi/handoff.go` (`handoffArgs` `:57-69`, `toIntakeArgs` `:71-81`, `check` `:108`, `handoffResult` `:126-134`, `handoffDraft` `:152-162`, `handoffChecked` `:164-175`, `newHandoffChecked` `:182-195`, `handoffSchema` `:221-238`, `handoffTool` `:265-273`, `handoffCheckFor` `:1182-1185` and `:1309-1316`, `writeHandoffError` `:1429-1441`), `internal/humanapi/intake.go` (`intakeArgs` `:215-229`, `intakePlanTool` `:333-337`), `internal/humanapi/server.go` (the `Server` struct, after `IssueStarter`, `:247`), `internal/humanapi/access.go` (`writes`, `:75-94`)

**Interfaces:**
- Consumes: `(*Server).projectFor`, `errNoSuchProject`, `errProjectsUnavailable` (phase 2, Task 5); `(*Server).projects`, `Server.Projects` (phase 2, Task 4); `projectwire.ParseSelector`, `SameOwner` (Task 1); `runrequest.ProjectMember` (Task 4); `readHandoff`, `saveHandoff`, `toolError`, `viewResult` (existing).
- Produces:
  - `humanapi.ProjectLinker` (interface: `LinkProjectMember(ctx, accessToken string, m runrequest.ProjectMember) error`) and `Server.ProjectLinks ProjectLinker`.
  - `handoffProject{ID, Title, URL, Repository string; Issue int}` (JSON `id`, `title`, `url`, `repository`, `issue`).
  - The refusals `errProjectUnknown`, `errProjectClosed`, `errProjectOtherOwner`, `errProjectUnavailable` (`toolError` constants) and `errProjectReadOnly(repository string) toolError`, codes `project_unknown`, `project_closed`, `project_other_owner`, `project_unavailable`, `project_read_only`; HTTP `404`, `409`, `400`, `503`, `403`.
  - `(*Server).writesRepository(ctx, repository string, p authn.Principal) (bool, error)`, `writes()`' rule for a repository with no room: no admin shortcut.
  - `(*Server).handoffProjectID(ctx, p, spelled string) (string, error)`; `(*Server).handoffProjectFor(ctx, p, id, repository string) (*handoffProject, error)`, `nil, nil` for an empty id.
  - `handoffArgs.Project`, `intakeArgs.Project` (stored in `handoffs.args`), `handoffResult.Project`, `handoffDraft.Project`, `handoffChecked.Project`: all `project`, the last three `*handoffProject` and omitted when empty.
  - `(*Server).handoffPlan(ctx, p, a handoffArgs) (any, error)`: today's `handoffTool` body after its argument check.

The project is resolved three times, each before anything is filed: when `handoff` begins, before the planner runs or a row is stored; once the plan and so its repository exist; and in `handoffCheckFor`, which every check and every start goes through.

- [ ] **Step 1: Write the failing tests**

Create `internal/humanapi/handoffproject_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// projectFar is an open project whose umbrella is in another GitHub owner than the plans'.
const projectFar = "n5h7c4sb"

// fakeProjectLinker records each link as "<token> <project> <umbrella>#<n> <repository>#<n>" and
// fails the issues fail names.
type fakeProjectLinker struct {
	mu    sync.Mutex
	calls []string
	fail  map[int]error
}

func (f *fakeProjectLinker) LinkProjectMember(_ context.Context, token string, m runrequest.ProjectMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s %s %s#%d %s#%d", token, m.Project, m.UmbrellaRepository, m.UmbrellaIssue, m.Repository, m.Issue))
	return f.fail[m.Issue]
}

func (f *fakeProjectLinker) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// handoffProjects is an open project on Smana/a#412, a closed one on Smana/a#300 and an open one
// on Other/x#5.
func handoffProjects() *fakeProjects {
	return &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen),
		testProject(projectOld, "Smana/a", 300, factoryv1.ProjectClosed),
		testProject(projectFar, "Other/x", 5, factoryv1.ProjectOpen),
	}}
}

// handoffProjectEnv plans drafts on Smana/ai-native-ref, which dev, dev2 and dev3 write. dev
// reads and writes the umbrellas' repositories; dev3 reads Smana/a and cannot write it, so sees
// its projects and adds to none; dev2 reads neither, so no project is visible to dev2.
func handoffProjectEnv(t *testing.T, links *fakeProjectLinker, opts ...option) (env, *memHandoffStore) {
	t.Helper()
	st := newMemHandoffStore()
	w := world(map[string][]string{"Smana/a": {"dev", "dev3"}, "Other/x": {"dev"}})
	w.set(func() {
		w.writes = map[string][]string{
			"smana/ai-native-ref": {"dev", "dev2", "dev3"}, "Smana/ai-native-ref": {"dev", "dev2", "dev3"},
			"Smana/a": {"dev"}, "Other/x": {"dev"},
		}
	})
	base := []option{mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
		projectsOn(handoffProjects()),
		func(s *Server, _ *fanout.Hub, _ *hubView) { s.StartDefault, s.ProjectLinks = true, links }}
	return setup(t, append(base, opts...)...), st
}

// as is user's MCP caller with a token of their own, which the factory's link route needs.
func as(user string) http.Header { return viaRoomctl(user, "X-Test-Token", "tok-"+user) }

func draftInto(project string) map[string]any {
	args := map[string]any{
		"repository": "Smana/ai-native-ref",
		"issues":     []map[string]any{{"title": "intake: slice 1", "body": featureDraftBody}},
	}
	if project != "" {
		args["project"] = project
	}
	return args
}

func TestHandoffResolvesItsProjectBeforeAnythingIsStored(t *testing.T) {
	for _, tc := range []struct {
		name    string
		h       http.Header
		project string
		refused string // the refusal's code; "" is a stored handoff into projectSSO
	}{
		{"the id", as("dev"), projectSSO, ""},
		{"owner/name#N, in another case", as("dev"), "smana/A#412", ""},
		{"the umbrella's URL", as("dev"), "https://github.com/Smana/a/issues/412", ""},
		{"a project that does not exist", as("dev"), "aaaaaaaa", "project_unknown"},
		{"an umbrella that is no project", as("dev"), "Smana/a#999", "project_unknown"},
		{"a project the caller may not see", as("dev2"), projectSSO, "project_unknown"},
		{"a project the caller may not see, by its umbrella", as("dev2"), "Smana/a#412", "project_unknown"},
		{"a closed project", as("dev"), projectOld, "project_closed"},
		{"a closed project the caller may not see", as("dev2"), projectOld, "project_unknown"},
		{"a project the caller sees and cannot write", as("dev3"), projectSSO, "project_read_only"},
		{"a closed project the caller sees and cannot write is closed first", as("dev3"), projectOld, "project_closed"},
		{"an admin with no GitHub write on the umbrella's repository", viaRoomctl("boss", "X-Test-Admin", "1", "X-Test-Token", "tok-boss"), projectSSO, "project_read_only"},
		{"a project of another owner", as("dev"), projectFar, "project_other_owner"},
		{"a spelling that is none", as("dev"), "SSO for tenants", "invalid_arguments"},
		{"a caller with no token of their own", viaRoomctl("dev"), projectSSO, "project_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, st := handoffProjectEnv(t, &fakeProjectLinker{})
			got := call(t, e, tc.h, "handoff", draftInto(tc.project))
			if tc.refused != "" {
				if !got.isError || !strings.HasPrefix(got.text, tc.refused+":") {
					t.Fatalf("got %+v, want %s", got, tc.refused)
				}
				if rows := st.all(); len(rows) != 0 {
					t.Fatalf("a refused project stored %d handoffs", len(rows))
				}
				return
			}
			var out handoffResult
			if got.isError || json.Unmarshal(got.structured, &out) != nil {
				t.Fatalf("handoff: %s", got.text)
			}
			want := handoffProject{ID: projectSSO, Title: "Project 412", URL: "https://github.com/Smana/a/issues/412", Repository: "Smana/a", Issue: 412}
			if out.Project == nil || *out.Project != want {
				t.Fatalf("project %+v, want %+v", out.Project, want)
			}
			// The text names the project by ids only: its title is GitHub's text.
			if !strings.Contains(got.text, "Project: Smana/a#412 ("+projectSSO+")") || strings.Contains(got.text, "Project 412") {
				t.Fatalf("text:\n%s", got.text)
			}
			rows := st.all()
			if len(rows) != 1 || !strings.Contains(string(rows[0].Args), `"project":"`+projectSSO+`"`) {
				t.Fatalf("stored %+v", rows)
			}
		})
	}
}

// Unknown, invisible and switched off are one answer, word for word.
func TestAnUnknownAndAnInvisibleProjectReadAlike(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	off, _ := handoffProjectEnv(t, &fakeProjectLinker{}, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = nil })
	unknown := call(t, e, as("dev2"), "handoff", draftInto("aaaaaaaa"))
	for name, got := range map[string]toolCall{
		"invisible":            call(t, e, as("dev2"), "handoff", draftInto(projectSSO)),
		"invisible and closed": call(t, e, as("dev2"), "handoff", draftInto(projectOld)),
		"the view is off":      call(t, off, as("dev"), "handoff", draftInto(projectSSO)),
	} {
		if !got.isError || got.text != unknown.text {
			t.Errorf("%s: %q, want %q", name, got.text, unknown.text)
		}
	}
	if !strings.HasPrefix(unknown.text, "project_unknown:") {
		t.Fatalf("unknown: %q", unknown.text)
	}
}

func TestASponsoredHandoffNamesNoProject(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withSponsored(sponsoredP), actorOn(&actLog{}), withHandoffs(st), projectsOn(handoffProjects()),
		func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectLinks = &fakeProjectLinker{} })
	got := call(t, e, bearer("slack-app"), "handoff", map[string]any{"text": "the install link in the README is dead",
		"on_behalf_of": "slack:T01ABC/U02DEF", "project": projectSSO})
	if !got.isError || !strings.HasPrefix(got.text, "project_unknown:") {
		t.Fatalf("got %+v", got)
	}
	if rows := st.all(); len(rows) != 0 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
}

// Seeing a project is not adding to it. The refusal names the umbrella's repository to a caller
// who reads it already; one who cannot read it gets the unknown project's answer, word for word.
func TestHandoffIntoAProjectNeedsWriteOnItsUmbrella(t *testing.T) {
	e, st := handoffProjectEnv(t, &fakeProjectLinker{})
	seen := call(t, e, as("dev3"), "handoff", draftInto(projectSSO))
	if want := "project_read_only: you can see this project but cannot add to it: you need write access to Smana/a"; !seen.isError || !strings.HasPrefix(seen.text, want) {
		t.Fatalf("got %+v, want %q", seen, want)
	}
	unseen := call(t, e, as("dev2"), "handoff", draftInto(projectSSO))
	unknown := call(t, e, as("dev2"), "handoff", draftInto("aaaaaaaa"))
	if !unseen.isError || unseen.text != unknown.text || !strings.HasPrefix(unseen.text, "project_unknown:") {
		t.Fatalf("invisible %q, unknown %q", unseen.text, unknown.text)
	}
	if rows := st.all(); len(rows) != 0 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
	// The pages and the filters ask for read alone: dev3 still filters the room list by the project.
	if got := call(t, e, as("dev3"), "rooms_list", map[string]any{"project": projectSSO}); got.isError {
		t.Fatalf("rooms_list: %+v", got)
	}
}

// The write is asked again at every check: a handoff begun with it is refused once it is gone,
// and nothing is filed.
func TestHandoffCheckRefusesOnceTheUmbrellaIsReadOnly(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev"}})
	w.set(func() {
		w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}, "Smana/ai-native-ref": {"dev"}, "Smana/a": {"dev"}}
	})
	links := &fakeProjectLinker{}
	e, st := handoffProjectEnv(t, links, w.option()) // this world replaces the env's own
	if began := call(t, e, as("dev"), "handoff", draftInto(projectSSO)); began.isError {
		t.Fatalf("handoff: %s", began.text)
	}
	rows := st.all()
	if len(rows) != 1 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
	// dev keeps read and loses write on the umbrella's repository; the caches lapse.
	w.set(func() { w.now = w.now.Add(10 * time.Minute); w.writes["Smana/a"] = nil })
	check := call(t, e, as("dev"), "handoff_check", map[string]any{"id": rows[0].ID})
	if !check.isError || !strings.HasPrefix(check.text, "project_read_only:") {
		t.Fatalf("check: %+v", check)
	}
	if got := links.seen(); len(got) != 0 {
		t.Fatalf("linked %v", got)
	}
}

// With no repository argument the plan picks the one served repository: the owner is checked
// once the plan knows it, and again by every check of the stored handoff.
func TestHandoffChecksTheOwnerOnceThePlanHasARepository(t *testing.T) {
	e, st := handoffProjectEnv(t, &fakeProjectLinker{})
	args := draftInto(projectFar)
	delete(args, "repository")
	got := call(t, e, as("dev"), "handoff", args)
	if !got.isError || !strings.HasPrefix(got.text, "project_other_owner:") {
		t.Fatalf("got %+v", got)
	}
	rows := st.all()
	if len(rows) != 1 {
		t.Fatalf("stored %d handoffs, want the one the refusal came after", len(rows))
	}
	check := call(t, e, as("dev"), "handoff_check", map[string]any{"id": rows[0].ID})
	if !check.isError || !strings.HasPrefix(check.text, "project_other_owner:") {
		t.Fatalf("check: %+v", check)
	}
}

func TestHandoffCheckResolvesTheProjectAgain(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	began := call(t, e, as("dev"), "handoff", draftInto(projectSSO))
	var out handoffResult
	if began.isError || json.Unmarshal(began.structured, &out) != nil {
		t.Fatalf("handoff: %s", began.text)
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		req.Header = header("dev", "X-Test-Token", "tok-dev").Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}

	check := call(t, e, as("dev"), "handoff_check", map[string]any{"id": out.ID})
	var checked handoffChecked
	if check.isError || json.Unmarshal(check.structured, &checked) != nil || checked.Project == nil || checked.Project.ID != projectSSO {
		t.Fatalf("check: %s %+v", check.text, checked.Project)
	}
	if rec := post("/api/handoffs/"+out.ID+"/check", `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"project":{"id":"`+projectSSO+`"`) {
		t.Fatalf("HTTP check: %d %s", rec.Code, rec.Body.String())
	}
	// A continuation carries no project of its own: the stored one stands.
	if got := call(t, e, as("dev"), "handoff", map[string]any{"id": out.ID, "acceptRest": true, "project": projectOld}); !got.isError ||
		!strings.HasPrefix(got.text, "invalid_arguments:") {
		t.Fatalf("a continuation with project: %+v", got)
	}

	// The umbrella is closed between the handoff and its check.
	e.srv.Projects = &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectClosed)}}
	if got := call(t, e, as("dev"), "handoff_check", map[string]any{"id": out.ID}); !got.isError || !strings.HasPrefix(got.text, "project_closed:") {
		t.Fatalf("check after the close: %+v", got)
	}
	if rec := post("/api/handoffs/"+out.ID+"/check", `{}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"project_closed"`) {
		t.Fatalf("HTTP check after the close: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/handoffs/"+out.ID+"/start", `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("HTTP start after the close: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandoffRouteCodesAProjectRefusal(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	post := func(h http.Header, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs", strings.NewReader(string(raw)))
		req.Header = h.Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}
	dev := header("dev", "X-Test-Token", "tok-dev")
	for _, tc := range []struct {
		name    string
		h       http.Header
		project string
		code    int
		want    string
	}{
		{"created with its project", dev, projectSSO, http.StatusOK, `"project":{"id":"` + projectSSO + `"`},
		{"unknown", dev, "aaaaaaaa", http.StatusNotFound, `"error":"project_unknown"`},
		{"closed", dev, projectOld, http.StatusConflict, `"error":"project_closed"`},
		{"another owner", dev, projectFar, http.StatusBadRequest, `"error":"project_other_owner"`},
		{"seen, and not writable", header("dev3", "X-Test-Token", "tok-dev3"), projectSSO, http.StatusForbidden, `"error":"project_read_only"`},
		{"no token of the caller's own", header("dev"), projectSSO, http.StatusServiceUnavailable, `"error":"project_unavailable"`},
		{"a spelling that is none", dev, "SSO for tenants", http.StatusBadRequest, `"error":"invalid_arguments"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := post(tc.h, draftInto(tc.project))
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.code, tc.want)
			}
		})
	}
}

// intake_plan shares handoff's stored arguments, and files into no project.
func TestIntakePlanTakesNoProject(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	_, err := e.srv.intakePlanTool(t.Context(), authn.Principal{Kind: envelope.ActorHuman, ID: "human:dev", Sub: "dev"},
		json.RawMessage(`{"text":"the install link is dead","project":"`+projectSSO+`"}`))
	if err == nil || !strings.HasPrefix(err.Error(), "invalid_arguments:") {
		t.Fatalf("got %v", err)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestHandoffResolvesItsProject|TestAnUnknownAndAnInvisible|TestASponsoredHandoff|TestHandoffChecksTheOwner|TestHandoffCheckResolves|TestHandoffRouteCodes|TestIntakePlanTakesNoProject' ./internal/humanapi/`
Expected: FAIL to build, `s.ProjectLinks undefined` and `undefined: handoffProject`.

- [ ] **Step 3: Write `internal/humanapi/handoffproject.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/runrequest"
)

// ProjectLinker shows a filed issue under a project's umbrella issue: the factory's link route,
// called with the person's own token. runrequest.Factory implements it.
type ProjectLinker interface {
	LinkProjectMember(ctx context.Context, accessToken string, m runrequest.ProjectMember) error
}

// handoffProject is the project a handoff files into, as its results name it: enough to find the
// umbrella issue and to link an issue under it by hand. Title is GitHub's text: it is data in a
// structured result and never part of a tool's text.
type handoffProject struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
}

// The refusals of a handoff's project. errProjectUnknown is one answer, word for word, for a
// project that does not exist, one the caller may not see, one whose access check could not run,
// a sponsored caller and a broker with the Projects view off: none tells that a project exists.
const (
	errProjectUnknown     = toolError("project_unknown: there is no such project, or you may not see it; maku projects lists the ones you may")
	errProjectClosed      = toolError("project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project")
	errProjectOtherOwner  = toolError("project_other_owner: a project's issues share its umbrella's GitHub owner; hand off without project, or name a project of that owner")
	errProjectUnavailable = toolError("project_unavailable: projects cannot be read or linked right now; try again, or hand off without project")
)

// errProjectReadOnly refuses a caller who sees the project and may not add to it: adding changes
// the umbrella issue, for which GitHub asks triage on its repository, and write is the nearest
// level the check knows at or above it. It names the umbrella's repository, which the caller
// reads already; a caller who cannot read it never gets this far (errProjectUnknown).
func errProjectReadOnly(repository string) toolError {
	return toolError("project_read_only: you can see this project but cannot add to it: you need write access to " + repository)
}

// handoffProjectStatus is the HTTP status of a project refusal on the handoff routes, by its
// code, 0 for any other refusal.
func handoffProjectStatus(e toolError) int {
	code, _, _ := strings.Cut(string(e), ":")
	switch code {
	case "project_unknown":
		return http.StatusNotFound
	case "project_closed":
		return http.StatusConflict
	case "project_other_owner":
		return http.StatusBadRequest
	case "project_read_only":
		return http.StatusForbidden
	case "project_unavailable":
		return http.StatusServiceUnavailable
	}
	return 0
}

// handoffProjectID is the id of the project a caller spelled: its id as it is, or the project
// whose umbrella issue the reference or the URL names. It decides nothing about visibility:
// handoffProjectFor does, on the id.
func (s *Server) handoffProjectID(ctx context.Context, p authn.Principal, spelled string) (string, error) {
	sel, err := projectwire.ParseSelector(spelled)
	if err != nil {
		return "", toolError("invalid_arguments: project is a project's id, owner/name#N or its umbrella issue's URL")
	}
	if p.Sponsored || s.Projects == nil {
		return "", errProjectUnknown
	}
	if sel.ID != "" {
		return sel.ID, nil
	}
	all, err := s.projects(ctx)
	if err != nil {
		return "", errProjectUnavailable
	}
	for i := range all {
		if sel.Matches(all[i].Name, all[i].Spec.Repository, int(all[i].Spec.Issue)) {
			return all[i].Name, nil
		}
	}
	return "", errProjectUnknown
}

// handoffProjectFor is project id as a handoff of p may file into it, nil for no id. It must be
// an open project p may see and whose umbrella repository p writes on GitHub (writesRepository:
// no admin shortcut, so an admin without that write is refused as anyone is), in the GitHub
// owner of repository when the plan has one (projectwire.SameOwner), and the broker must be
// able to ask the factory for the link as p: a caller with no token of their own (human.mode
// local) files into no project. Seeing comes first: a project p may not see is unknown, whatever
// p writes. The project is read live, never from the list's memo.
func (s *Server) handoffProjectFor(ctx context.Context, p authn.Principal, id, repository string) (*handoffProject, error) {
	if id == "" {
		return nil, nil
	}
	if p.Sponsored || s.Projects == nil {
		return nil, errProjectUnknown
	}
	if s.ProjectLinks == nil || p.AccessToken == "" {
		return nil, errProjectUnavailable
	}
	view, _, err := s.projectFor(ctx, id, p)
	switch {
	case errors.Is(err, errProjectsUnavailable):
		return nil, errProjectUnavailable
	case err != nil: // none, invisible, or a check that could not run: one answer
		return nil, errProjectUnknown
	case view.State != factoryv1.ProjectOpen:
		return nil, errProjectClosed
	}
	adds, err := s.writesRepository(ctx, view.Repository, p)
	switch {
	case err != nil: // the check could not run: transient, and the project is one p sees
		return nil, errProjectUnavailable
	case !adds:
		return nil, errProjectReadOnly(view.Repository)
	case repository != "" && !projectwire.SameOwner(view.Repository, repository):
		return nil, errProjectOtherOwner
	}
	return &handoffProject{ID: view.ID, Title: view.Title, URL: view.URL, Repository: view.Repository, Issue: view.Issue}, nil
}

// handoffWithProject names the project in handoff's answer, once the plan and so its repository
// exist: the stored project is resolved again against it, so a plan that landed in another owner
// is refused here as it will be at every later check. A handoff that names no project is
// returned as it is. The line added to the text carries ids only.
func (s *Server) handoffWithProject(ctx context.Context, p authn.Principal, a handoffArgs, out any) (any, error) {
	if a.ID == "" && a.Project == "" {
		return out, nil
	}
	vr, ok := out.(viewResult)
	if !ok {
		return out, nil
	}
	res, ok := vr.data.(handoffResult)
	if !ok || res.ID == "" {
		return out, nil
	}
	surface := intake.SurfaceSession
	if p.Sponsored {
		surface = intake.SurfaceSlack
	}
	_, stored, plan, err := s.readHandoff(ctx, p, res.ID, a.OnBehalfOf, false, surface)
	if err != nil {
		return nil, err
	}
	if stored.Project == "" {
		return out, nil
	}
	project, err := s.handoffProjectFor(ctx, p, stored.Project, plan.Repository)
	if err != nil {
		return nil, err
	}
	line := "\nProject: " + project.Repository + "#" + strconv.Itoa(project.Issue) + " (" + project.ID + "). Each issue is linked under it when it is filed."
	res.Project = project
	res.Text += line
	vr.text, vr.data = vr.text+line, res
	return vr, nil
}
```

- [ ] **Step 4: Carry `project` through the handoff**

In `internal/humanapi/access.go`, give `writes`' rule a form that takes a repository: a project's umbrella has no room. Replace the `writes` function (`:75-94`) with:

```go
// writes reports whether p may write room's repository on GitHub, through the same Identity and
// Access the Slack route reads (HR28). No admin standing short-cuts it, as on Slack: a room with
// no repository, an unwired check, a sponsored principal or an unlinked caller writes nothing.
func (s *Server) writes(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (bool, error) {
	return s.writesRepository(ctx, room.Spec.Repository, p)
}

// writesRepository is writes' rule for a repository that is no room's: a project's umbrella.
func (s *Server) writesRepository(ctx context.Context, repository string, p authn.Principal) (bool, error) {
	if p.Sponsored || repository == "" || s.Access == nil || s.Identity == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := s.Identity.Login(ctx, p.Sub, repository)
	switch {
	case errors.Is(err, repoaccess.ErrNoRepository):
		return false, nil
	case err != nil:
		return false, err
	case login == "":
		return false, nil
	}
	return s.Access.CanWrite(ctx, repository, login)
}
```

In `internal/humanapi/server.go`, in the `Server` struct, right after the `IssueStarter` field:

```go
	// ProjectLinks asks the factory to show a filed issue under a project's umbrella issue, with
	// the caller's own token (Projects, phase 3). nil refuses a handoff's project
	// (project_unavailable). Only beside Projects.
	ProjectLinks ProjectLinker
```

In `internal/humanapi/intake.go`, add a field to `intakeArgs`, right after `Draft`:

```go
	// Project is the id of the maku project a handoff files into, resolved by handoff before it
	// is stored here. Never taken from intake_plan's caller.
	Project string `json:"project,omitempty"`
```

and in `intakePlanTool`, right after the `mcpwire.DecodeArgs` block and before `a.check(p)`:

```go
	if a.Project != "" {
		return nil, toolError("invalid_arguments: project is handoff's argument")
	}
```

In `internal/humanapi/handoff.go`:

Add a field to `handoffArgs`, after `Issues`:

```go
	Project    string              `json:"project"`
```

Add to the literal in `toIntakeArgs`:

```go
		Project:    a.Project,
```

In `check`, replace the continuation's condition and message (`:108-110`) with:

```go
	if a.Text != "" || a.Repository != "" || a.Context != "" || len(a.Candidates) > 0 || len(a.Evidence) > 0 || a.Project != "" {
		return toolError("invalid_arguments: a continuation takes id with answer or acceptRest; its project is the one it began with")
	}
```

Add a field at the end of `handoffResult`, of `handoffDraft` and of `handoffChecked`:

```go
	Project *handoffProject `json:"project,omitempty"`
```

Add to the literal in `newHandoffChecked`:

```go
		Project:         draft.Project,
```

In `handoffSchema`, insert after the `context` line:

```go
	`"project":{"type":"string","minLength":1,"maxLength":512},` +
```

Replace the head of `handoffTool`, from its signature through the `a.check(p)` block (`:265-272`), with the following, so that everything from `now := s.handoffNow()` down becomes the body of `handoffPlan`, unchanged:

```go
func (s *Server) handoffTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a handoffArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, toolError("invalid_arguments: pass {text} or {issues} to begin, or {id, answer} / {id, acceptRest: true} to continue")
	}
	if err := a.check(p); err != nil {
		return nil, err
	}
	if a.Project != "" {
		// Before the planner runs or a row is stored: the project is one this caller may file into.
		id, err := s.handoffProjectID(ctx, p, a.Project)
		if err != nil {
			return nil, err
		}
		if _, err := s.handoffProjectFor(ctx, p, id, a.Repository); err != nil {
			return nil, err
		}
		a.Project = id
	}
	out, err := s.handoffPlan(ctx, p, a)
	if err != nil {
		return nil, err
	}
	return s.handoffWithProject(ctx, p, a, out)
}

// handoffPlan is handoff once its arguments are checked and its project is an id: it begins a
// plan from text or from compiled issues, or continues a stored one.
func (s *Server) handoffPlan(ctx context.Context, p authn.Principal, a handoffArgs) (any, error) {
	now := s.handoffNow()
```

In `handoffCheckFor`, right after the `readHandoff` call and its error check (`:1182-1185`):

```go
	// Every check and every start comes through here: the project is resolved again, so an
	// umbrella closed since the handoff, or a caller who lost sight of it, files nothing.
	project, err := s.handoffProjectFor(ctx, p, storedArgs.Project, base.Repository)
	if err != nil {
		return planChecked{}, handoffDraft{}, err
	}
```

and add to the `handoffDraft` literal near the end of that function (`:1309-1316`):

```go
		Project:         project,
```

In `writeHandoffError`, replace the last two lines of the `toolError` branch

```go
		writeHandoffRefusal(w, http.StatusBadRequest, code, msg)
		return
```

with

```go
		status := http.StatusBadRequest
		if st := handoffProjectStatus(te); st != 0 {
			status = st
		}
		writeHandoffRefusal(w, status, code, msg)
		return
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ && go test -race -count=1 -run 'TestHandoff|TestAnUnknownAndAnInvisible|TestASponsoredHandoff|TestIntakePlan|TestRoomVisibility|TestWrites' ./internal/humanapi/`
Expected: no file listed, then `ok`. The existing handoff tests pass unchanged: a handoff without `project` takes none of the new branches, and `writes` answers as before through `writesRepository`.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi
git commit -m "feat(humanapi): resolve a handoff's project before anything is filed"
```

### Task 7: the web start links each issue

**Files:**
- Modify: `internal/humanapi/handoffproject.go`, `internal/humanapi/handoff.go` (`handoffStartIssue` `:1381-1386`, `handoffStartResponse` `:1388-1395`, `handoffStartRoute` `:1773-1791`), `internal/app/broker.go` (after `humans.HandoffStarts = st`, `:428`)
- Test: `internal/humanapi/handoffproject_test.go`

**Interfaces:**
- Consumes: `handoffDraft.Project`, `ProjectLinker`, `fakeProjectLinker`, `handoffProjectEnv` (Task 6); `runrequest.Factory.LinkProjectMember`, `ErrRefused` (Task 4); `fakeIssueStarter`, `fakeHandoffStarts` (existing).
- Produces: `projectLinked = "linked"`, `projectLinkFailed = "project_link_failed"`; `(*Server).linkToProject(ctx, p, project *handoffProject, repository string, issue int) string`; `handoffStartIssue.Link` and `handoffStartResponse.Link` (JSON `link`, omitted when the handoff names no project), `handoffStartResponse.Project` (JSON `project`).

A link that fails leaves the issue filed and the start a `201`: the issue's `link` says `project_link_failed`, and the response's `project` carries the umbrella's URL to link it by hand.

- [ ] **Step 1: Write the failing test**

Append to `internal/humanapi/handoffproject_test.go`:

```go
func TestTheWebStartLinksEachIssueUnderTheProject(t *testing.T) {
	twoSlices := func(project string) string {
		args := draftInto(project)
		args["issues"] = []map[string]any{
			{"title": "intake: slice 1", "body": featureDraftBody},
			{"title": "intake: slice 2", "body": featureDraftBody, "dependsOn": []int{1}},
		}
		raw, _ := json.Marshal(args)
		return string(raw)
	}
	for _, tc := range []struct {
		name      string
		project   string
		fail      map[int]error
		wantLinks []string // each filed issue's link
		wantCalls []string
	}{
		{name: "both linked", project: projectSSO, wantLinks: []string{"linked", "linked"},
			wantCalls: []string{
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
			}},
		{name: "a failed link leaves the issue filed", project: projectSSO,
			fail:      map[int]error{102: runrequest.ErrRefused{Status: http.StatusBadGateway, Reason: "link_failed"}},
			wantLinks: []string{"linked", "project_link_failed"},
			wantCalls: []string{
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
			}},
		{name: "no project, no link", project: "", wantLinks: []string{"", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			links := &fakeProjectLinker{fail: tc.fail}
			starter, starts := &fakeIssueStarter{}, &fakeHandoffStarts{}
			e, _ := handoffProjectEnv(t, links, func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.IssueStarter, s.HandoffStarts = starter, starts
			})
			post := func(path, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
				req.Header = header("dev", "X-Test-Token", "tok-dev").Clone()
				rec := httptest.NewRecorder()
				e.srv.Routes().ServeHTTP(rec, req)
				return rec
			}
			created := post("/api/handoffs", twoSlices(tc.project))
			var c handoffCreateResponse
			if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &c) != nil || c.ID == "" {
				t.Fatalf("create: %d %s", created.Code, created.Body.String())
			}
			rec := post("/api/handoffs/"+c.ID+"/start", `{}`)
			var started handoffStartResponse
			if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &started) != nil || len(started.Issues) != 2 {
				t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
			}
			if len(starter.reqs) != 2 || len(starts.recs) != 2 {
				t.Fatalf("filed %d, recorded %d, want 2 each", len(starter.reqs), len(starts.recs))
			}
			got := []string{started.Issues[0].Link, started.Issues[1].Link}
			if !slices.Equal(got, tc.wantLinks) || started.Link != tc.wantLinks[0] {
				t.Fatalf("links %v (first %q), want %v", got, started.Link, tc.wantLinks)
			}
			if calls := links.seen(); !slices.Equal(calls, tc.wantCalls) {
				t.Fatalf("calls %v, want %v", calls, tc.wantCalls)
			}
			if tc.project == "" {
				if started.Project != nil || strings.Contains(rec.Body.String(), `"link"`) || strings.Contains(rec.Body.String(), `"project"`) {
					t.Fatalf("a handoff without project names one: %s", rec.Body.String())
				}
				return
			}
			if started.Project == nil || started.Project.URL != "https://github.com/Smana/a/issues/412" {
				t.Fatalf("project %+v", started.Project)
			}
		})
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 -run TestTheWebStartLinksEachIssueUnderTheProject ./internal/humanapi/`
Expected: FAIL to build, `started.Issues[0].Link undefined`.

- [ ] **Step 3: Add the link**

Append to `internal/humanapi/handoffproject.go`:

```go
// A filed issue's link under its handoff's project, in every result that lists the issue.
const (
	projectLinked     = "linked"
	projectLinkFailed = "project_link_failed"
)

// linkToProject asks the factory to show repository#issue under project's umbrella, as p: ""
// for no project, projectLinked, or projectLinkFailed. The issue stays filed either way. The
// log carries ids and the factory's reason code only.
func (s *Server) linkToProject(ctx context.Context, p authn.Principal, project *handoffProject, repository string, issue int) string {
	if project == nil {
		return ""
	}
	reason := "not_configured"
	if s.ProjectLinks != nil && issue > 0 {
		err := s.ProjectLinks.LinkProjectMember(ctx, p.AccessToken, runrequest.ProjectMember{Project: project.ID,
			UmbrellaRepository: project.Repository, UmbrellaIssue: project.Issue, Repository: repository, Issue: issue})
		if err == nil {
			return projectLinked
		}
		reason = "unreachable"
		var ref runrequest.ErrRefused
		if errors.As(err, &ref) {
			reason = ref.Reason
		}
	}
	s.log().Warn("project link failed", "project", project.ID, "repository", repository, "issue", issue, "reason", reason)
	return projectLinkFailed
}
```

In `internal/humanapi/handoff.go`, add a field at the end of `handoffStartIssue`:

```go
	// Link is the issue's link under the handoff's project: linked or project_link_failed.
	// Absent when the handoff names no project.
	Link string `json:"link,omitempty"`
```

and two at the end of `handoffStartResponse`:

```go
	// Link is the first issue's link; Project is the handoff's project, with the umbrella's URL
	// to link an issue under it by hand. Both absent when the handoff names none.
	Link    string          `json:"link,omitempty"`
	Project *handoffProject `json:"project,omitempty"`
```

In `handoffStartRoute`, replace the `results = append(...)` statement at the end of the filing loop with:

```go
		results = append(results, handoffStartIssue{
			Index:  v.index,
			Issue:  filed.Number,
			URL:    filed.URL,
			Labels: labels,
			Link:   s.linkToProject(ctx, p, draft.Project, draft.Repository, filed.Number),
		})
```

and the `resp := handoffStartResponse{...}` literal with:

```go
	resp := handoffStartResponse{
		Repository: draft.Repository,
		Issue:      results[0].Issue,
		URL:        results[0].URL,
		Labels:     results[0].Labels,
		Viewer:     login,
		Link:       results[0].Link,
		Project:    draft.Project,
	}
```

- [ ] **Step 4: Wire the factory**

In `internal/app/broker.go`, right after `humans.HandoffStarts = st`:

```go
	if cfg.Human.Projects.Enabled && cfg.FactoryURL != "" {
		// Projects, phase 3: the factory links a filed issue under its project's umbrella, asked
		// with the caller's own token. The URL is the config's, never a request's.
		humans.ProjectLinks = runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
	}
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ internal/app/ && go build ./... && go test -race -count=1 -run 'TestHandoff|TestTheWebStart' ./internal/humanapi/`
Expected: no file listed, then `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi internal/app/broker.go
git commit -m "feat(humanapi): link a web start's issues under the handoff's project"
```

### Task 8: `handoff_link`, for an issue the developer's `gh` filed

**Files:**
- Modify: `internal/humanapi/handoffproject.go`, `internal/humanapi/mcp.go` (`mcpCall`, `:355-360`), `internal/humanapi/server.go` (after the `POST /api/handoffs/{id}/start` route, `:394`), `website/content/docs/reference/api.md` (`:926-931`, `:1124`)
- Test: `internal/humanapi/handoffproject_test.go`

**Interfaces:**
- Consumes: `handoffProjectFor`, `linkToProject`, `readHandoff`, `writeHandoffError`, `writeHandoffRefusal`, `mcpAllow`, `mcpContext` (existing and Tasks 6, 7).
- Produces: the unlisted MCP tool `handoff_link {id, issues}`, refused to a sponsored principal as an unknown tool; `POST /api/handoffs/{id}/links` with `{"issues":[n,...]}`; both answer `handoffLinks{Project *handoffProject; Repository string; Issues []handoffLinkIssue}` (JSON `project`, `repository`, `issues`), `handoffLinkIssue{Issue int; Link string}` (JSON `issue`, `link`). `maxHandoffLinks = 5`.

The caller names issue numbers only. The project is the one stored with their own handoff, and the repository is the stored plan's: neither is taken from the request.

- [ ] **Step 1: Write the failing tests**

Append to `internal/humanapi/handoffproject_test.go`:

```go
func TestHandoffLink(t *testing.T) {
	links := &fakeProjectLinker{fail: map[int]error{102: runrequest.ErrRefused{Status: http.StatusBadGateway, Reason: "link_failed"}}}
	e, _ := handoffProjectEnv(t, links)
	begin := func(project string) string {
		t.Helper()
		got := call(t, e, as("dev"), "handoff", draftInto(project))
		var out handoffResult
		if got.isError || json.Unmarshal(got.structured, &out) != nil {
			t.Fatalf("handoff: %s", got.text)
		}
		return out.ID
	}
	into, plain := begin(projectSSO), begin("")

	got := call(t, e, as("dev"), "handoff_link", map[string]any{"id": into, "issues": []int{101, 102}})
	var res handoffLinks
	if got.isError || json.Unmarshal(got.structured, &res) != nil {
		t.Fatalf("handoff_link: %s", got.text)
	}
	want := []handoffLinkIssue{{Issue: 101, Link: "linked"}, {Issue: 102, Link: "project_link_failed"}}
	if res.Project == nil || res.Project.ID != projectSSO || res.Repository != "smana/ai-native-ref" || !slices.Equal(res.Issues, want) {
		t.Fatalf("got %+v", res)
	}
	if got.text != "#101: linked\n#102: project_link_failed" {
		t.Fatalf("text %q", got.text)
	}
	if calls := links.seen(); !slices.Equal(calls, []string{
		"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
		"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
	}) {
		t.Fatalf("calls %v", calls)
	}

	for _, tc := range []struct {
		name string
		h    http.Header
		args map[string]any
		want string
	}{
		{"a handoff that names no project", as("dev"), map[string]any{"id": plain, "issues": []int{101}}, "invalid_arguments:"},
		{"another person's handoff", as("dev2"), map[string]any{"id": into, "issues": []int{101}}, "handoff_expired:"},
		{"no issue", as("dev"), map[string]any{"id": into, "issues": []int{}}, "invalid_arguments:"},
		{"six issues", as("dev"), map[string]any{"id": into, "issues": []int{1, 2, 3, 4, 5, 6}}, "invalid_arguments:"},
		{"an issue number that is none", as("dev"), map[string]any{"id": into, "issues": []int{0}}, "invalid_arguments:"},
		{"an issue named twice", as("dev"), map[string]any{"id": into, "issues": []int{7, 7}}, "invalid_arguments:"},
		{"a repository of the caller's choosing", as("dev"), map[string]any{"id": into, "issues": []int{7}, "repository": "Other/x"}, "invalid_arguments:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(links.seen())
			got := call(t, e, tc.h, "handoff_link", tc.args)
			if !got.isError || !strings.HasPrefix(got.text, tc.want) {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
			if after := len(links.seen()); after != before {
				t.Fatalf("a refused call linked %d issues", after-before)
			}
		})
	}

	// The tool is the relay's own: no list names it.
	_, listed := rpc(t, e, as("dev"), "tools/list", map[string]any{})
	if raw, _ := json.Marshal(listed); strings.Contains(string(raw), "handoff_link") {
		t.Fatal("handoff_link is listed")
	}
}

func TestHandoffLinksRoute(t *testing.T) {
	links := &fakeProjectLinker{}
	e, _ := handoffProjectEnv(t, links)
	began := call(t, e, as("dev"), "handoff", draftInto(projectSSO))
	var out handoffResult
	if began.isError || json.Unmarshal(began.structured, &out) != nil {
		t.Fatalf("handoff: %s", began.text)
	}
	post := func(h http.Header, id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs/"+id+"/links", strings.NewReader(body))
		req.Header = h.Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}
	dev := header("dev", "X-Test-Token", "tok-dev")
	rec := post(dev, out.ID, `{"issues":[101]}`)
	var res handoffLinks
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil ||
		!slices.Equal(res.Issues, []handoffLinkIssue{{Issue: 101, Link: "linked"}}) || res.Project == nil {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	for _, tc := range []struct {
		name string
		h    http.Header
		id   string
		body string
		code int
		want string
	}{
		{"another person's handoff", header("dev2", "X-Test-Token", "tok-dev2"), out.ID, `{"issues":[101]}`, http.StatusNotFound, `"error":"handoff_expired"`},
		{"an unknown field", dev, out.ID, `{"issues":[101],"repository":"Other/x"}`, http.StatusBadRequest, `"error":"invalid_arguments"`},
		{"no issue", dev, out.ID, `{}`, http.StatusBadRequest, `"error":"invalid_arguments"`},
		{"a caller with no token of their own", header("dev"), out.ID, `{"issues":[101]}`, http.StatusServiceUnavailable, `"error":"project_unavailable"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := post(tc.h, tc.id, tc.body); rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.code, tc.want)
			}
		})
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestHandoffLink' ./internal/humanapi/`
Expected: FAIL to build, `undefined: handoffLinks`.

- [ ] **Step 3: Add the tool and the route**

Append to `internal/humanapi/handoffproject.go` (add `"encoding/json"`, `"io"`, `"slices"` and `"github.com/Smana/maku/internal/mcpwire"` to its imports):

```go
// maxHandoffLinks bounds one handoff_link call: a plan has at most five issues.
const maxHandoffLinks = 5

type handoffLinkArgs struct {
	ID     string `json:"id"`
	Issues []int  `json:"issues"`
}

// handoffLinkIssue is one issue's link under the project: linked or project_link_failed.
type handoffLinkIssue struct {
	Issue int    `json:"issue"`
	Link  string `json:"link"`
}

// handoffLinks is handoff_link's answer: the handoff's project, the plan's repository, and each
// issue's link in the order asked.
type handoffLinks struct {
	Project    *handoffProject    `json:"project"`
	Repository string             `json:"repository"`
	Issues     []handoffLinkIssue `json:"issues"`
}

var errHandoffLinkArgs = toolError("invalid_arguments: handoff_link takes {id, issues}: the handoff's id and 1 to 5 distinct issue numbers")

// handoffLink shows issues, filed on the plan's repository by the developer's own gh, under the
// project stored with their handoff. The caller names issue numbers only: the project is the
// stored one, resolved again here, and the repository is the stored plan's. The factory checks
// the caller once more before it links.
func (s *Server) handoffLink(ctx context.Context, p authn.Principal, a handoffLinkArgs) (handoffLinks, error) {
	id := strings.TrimSpace(a.ID)
	if id == "" || len(id) > 128 || len(a.Issues) == 0 || len(a.Issues) > maxHandoffLinks {
		return handoffLinks{}, errHandoffLinkArgs
	}
	for i, n := range a.Issues {
		if n <= 0 || slices.Contains(a.Issues[:i], n) {
			return handoffLinks{}, errHandoffLinkArgs
		}
	}
	if s.Handoffs == nil {
		return handoffLinks{}, errors.New("humanapi: no handoff store wired")
	}
	_, stored, plan, err := s.readHandoff(ctx, p, id, "", false, intake.SurfaceSession)
	if err != nil {
		return handoffLinks{}, err
	}
	if stored.Project == "" {
		return handoffLinks{}, toolError("invalid_arguments: this handoff names no project")
	}
	project, err := s.handoffProjectFor(ctx, p, stored.Project, plan.Repository)
	if err != nil {
		return handoffLinks{}, err
	}
	out := handoffLinks{Project: project, Repository: plan.Repository, Issues: make([]handoffLinkIssue, 0, len(a.Issues))}
	for _, n := range a.Issues {
		out.Issues = append(out.Issues, handoffLinkIssue{Issue: n, Link: s.linkToProject(ctx, p, project, plan.Repository, n)})
	}
	return out, nil
}

// handoffLinkTool is handoff_link on /mcp: maku mcp's own, called after its start filed with gh,
// and never listed. Its text is one line per issue, of numbers and the two link words.
func (s *Server) handoffLinkTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a handoffLinkArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, errHandoffLinkArgs
	}
	out, err := s.handoffLink(ctx, p, a)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(out.Issues))
	for _, is := range out.Issues {
		lines = append(lines, "#"+strconv.Itoa(is.Issue)+": "+is.Link)
	}
	return viewResult{text: strings.Join(lines, "\n"), data: out}, nil
}

// handoffLinksRoute is POST /api/handoffs/{id}/links: handoff_link for the terminal's maku start.
func (s *Server) handoffLinksRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", string(errHandoffLinkArgs))
		return
	}
	var in struct {
		Issues []int `json:"issues"`
	}
	if mcpwire.DecodeArgs(raw, &in) != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", string(errHandoffLinkArgs))
		return
	}
	ctx, cancel := mcpContext(r)
	defer cancel()
	out, err := s.handoffLink(ctx, p, handoffLinkArgs{ID: r.PathValue("id"), Issues: in.Issues})
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	writeJSON(w, out)
}
```

In `internal/humanapi/mcp.go`, in `mcpCall`'s switch, right after the `handoff_check` case:

```go
	case c.Name == "handoff_link" && !p.Sponsored: // maku mcp's own, after its start filed with gh
		t = mcpTool{name: "handoff_link", call: s.handoffLinkTool}
```

In `internal/humanapi/server.go`, right after the `POST /api/handoffs/{id}/start` route:

```go
	mux.HandleFunc("POST /api/handoffs/{id}/links", s.handoffLinksRoute)
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ && go test -race -count=1 -run 'TestHandoff|TestMCP' ./internal/humanapi/`
Expected: no file listed, then `ok`. `maku_mcp_calls_total` counts the new tool under `tool="handoff_link"`: a closed name, as `handoff_check` is.

- [ ] **Step 5: Update the API reference**

The reference ships with the code it describes. In `website/content/docs/reference/api.md`, the table rows are single long lines: each edit replaces an exact substring; find it with `grep -n`, and if it does not match, the row changed: make the same change by meaning.

(a) In the `/mcp` tool table's `handoff` row, replace

```markdown
or `id` with `answer` or `acceptRest: true` to continue; a sponsored principal's
```

with

```markdown
or `id` with `answer` or `acceptRest: true` to continue; `project?` on the first call, to [file into a project](#filing-into-a-project); a sponsored principal's
```

(b) In the `inbox` row, replace

```markdown
`since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?` |
```

with

```markdown
`since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?`, `project?` (a project, [named in one of three ways](#filing-into-a-project)) |
```

(c) In the `GET /api/rooms` row, in the sentence phase 2 wrote, replace

```markdown
`?project=<id>`, the rooms of that project's members
```

with

```markdown
`?project=<id>` (or the project as `owner/name#N`, or its umbrella issue's URL), the rooms of that project's members
```

(d) Insert this section right before the heading ``### Coordination on `/mcp` ``:

````markdown
### Filing into a project

`handoff` takes `project` on its first call, beside `text` or `issues`: the
[project]({{< relref "/docs/concepts/projects.md" >}}) the planned issues are filed under. A
project is named in one of three ways, at most 512 characters:

| Spelling | Example |
|---|---|
| Its id | `k3f7a2qz` |
| Its umbrella issue | `acme/platform#412` |
| That issue's URL | `https://github.com/acme/platform/issues/412` |

`rooms_list` and `inbox` take `project` in the same three spellings, and so does `?project=` on
[`GET /api/rooms`](#8080--human-api) and [`GET /api/needs`](#get-apineeds). There, a project that is unknown
or that the caller may not see lists nothing, with no error.

On `handoff` the broker resolves the project before it plans or stores anything, and again at each
check and each start. It must be an open project the caller may see, the caller must have write
access on GitHub to the umbrella issue's repository (seeing a project asks for read alone, and an
admin gets no shortcut), and once the plan names a repository, that repository must have the
umbrella's GitHub owner. A continuation (`id` with
`answer` or `acceptRest`) takes no `project`: the handoff keeps the one it began with. The
handoff's result, `POST /api/handoffs/{id}/check` and `handoff_check` carry
`project: {id, title, url, repository, issue}`; `title` is GitHub's text.

| Reason | HTTP on `/api/handoffs` | One line |
|---|---|---|
| `project_unknown` | `404` | there is no such project, or the caller may not see it. One answer for both, and for a sponsored principal, which sees no project, and for a broker with `human.projects.enabled` off |
| `project_closed` | `409` | the umbrella issue is closed; reopen it on GitHub, or hand off without `project` |
| `project_read_only` | `403` | the caller sees the project and cannot add to it: `you need write access to <umbrella repository>` |
| `project_other_owner` | `400` | the plan's repository has another GitHub owner than the umbrella's |
| `project_unavailable` | `503` | projects cannot be read or linked right now, or the caller carries no token of their own to pass to the factory (`human.mode: local`) |
| `invalid_arguments` | `400` | `project` is none of the three spellings |

Filing and linking are two steps, and the second never undoes the first. Each filed issue's
result carries `link`:

| `link` | Means |
|---|---|
| `linked` | the issue is a sub-issue of the umbrella issue |
| `project_link_failed` | the issue is filed, and is not linked: GitHub or the factory refused, or the issue already has a parent. Add it under the umbrella issue by hand |

`link` is absent when the handoff names no project. It is on
`POST /api/handoffs/{id}/start`'s answer (beside `project`, and on each entry of `issues` for a
whole plan) and on `maku mcp`'s `start` result in the same places.

`POST /api/handoffs/{id}/links` links issues that the developer's own `gh` filed. Its body is
`{"issues": [n, ...]}`, 1 to 5 distinct issue numbers of the handoff's repository; the project and
the repository are the stored handoff's, never the request's. It answers
`{project, repository, issues: [{issue, link}]}`, and the refusals above. `maku start` and
`maku mcp` call it after they file; on `/mcp` it is `handoff_link {id, issues}`, which
`tools/list` does not list and `maku mcp` refuses when a model calls it directly.

The broker asks the factory for each link with the caller's own token. The factory reads the
project again, and links only for a caller who can write the umbrella's repository and the
issue's.
````

Run: `task docs`
Expected: exit 0.

- [ ] **Step 6: Run the gate and open PR 2**

Run: `task check`
Expected: exit 0.

```bash
git add internal/humanapi website/content/docs/reference/api.md
git commit -m "feat(humanapi): link an issue filed with gh under its handoff's project"
git push -u origin feat/projects-handoff
gh pr create --title "feat(humanapi): file a handoff into a project" --body "$(cat <<'EOF'
## What

Phase 3 of Projects, slice 2 of 4.

- `handoff` takes `project`: a project's id, `owner/name#N` or the umbrella issue's URL. It is
  resolved before anything is planned or stored, and again at every check and start: an open
  project the caller may see and whose umbrella repository they may write, in the plan
  repository's GitHub owner.
- Refusals: `project_unknown` (unknown, invisible, sponsored caller or the view off, one answer),
  `project_closed`, `project_read_only` (seen, no write on the umbrella's repository; no admin
  shortcut), `project_other_owner`, `project_unavailable`.
- The project's id is stored in the handoff's argument document: no migration.
- The web start links each issue it files; `handoff_link` (unlisted) and
  `POST /api/handoffs/{id}/links` link an issue the developer's `gh` filed. A failed link leaves
  the issue filed and reads `project_link_failed` on that issue.
- `rooms_list` and `inbox` take `project`, in the same three spellings as `?project=`.

## Testing

`task check`
EOF
)"
```

---

## PR 3: `feat/projects-cli`

### Task 9: `maku mcp` takes `project` and links what `start` files

**Files:**
- Create: `internal/maku/projectlink.go`
- Test: `internal/maku/projectlink_test.go`, `internal/maku/start_test.go`, `internal/maku/toollist_test.go` (`:73`), `internal/maku/skill/skill_test.go`
- Modify: `internal/maku/handoffnext.go` (`handoffArgHelp` `:23-31`, `continuationOnly` `:51`), `internal/maku/start.go` (`handoffCheckShape` `:159-171`, `startTool` `:386-393` and `:461-489`, `FiledIssue` `:505-510`), `internal/maku/mcp.go` (`:240`), `internal/maku/skill/maku-handoff/SKILL.md` (after `:58`)

**Interfaces:**
- Consumes: the broker's `handoff_check` answer with `project` (Task 6) and its `handoff_link` tool (Task 8); `Relay.callBroker`, `issueNumber`, `OneLine`, `mcpwire.ToolResult` (existing).
- Produces: `maku.HandoffProject{ID, Title, URL, Repository string; Issue int}` with `Ref() string`; `maku.ProjectLinked`, `maku.ProjectLinkFailed`; `maku.HandoffLinks{Project *HandoffProject; Repository string; Issues []HandoffLinkIssue}` with `Link(issue int) string`; `maku.HandoffLinkIssue{Issue int; Link string}`; `FiledIssue.Link` (JSON `link`, omitted when empty); unexported `stampProjectLinks(ctx, call brokerCall, id, repo string, project *HandoffProject, out any) any`. `start`'s result gains `link` and `project` in `structuredContent` (and `link` on each of `issues`) and one more text part, only when the handoff names a project.

The relay sends `project` to the broker untouched: the broker's schema carries it (Task 6), and the broker resolves it. The relay's work is after `gh` filed: it asks the broker for the link, and says in the result which issues are linked.

- [ ] **Step 1: Write the failing tests**

Create `internal/maku/projectlink_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

var ssoProject = &HandoffProject{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
	Repository: "acme/platform", Issue: 412}

// linkBroker answers handoff_link with links by issue number, and records what it was asked.
type linkBroker struct {
	links map[int]string
	err   error
	asked []map[string]any
}

func (b *linkBroker) call(_ context.Context, tool string, args any) (string, json.RawMessage, bool, error) {
	if tool != "handoff_link" {
		return "", nil, true, nil
	}
	a, _ := args.(map[string]any)
	b.asked = append(b.asked, a)
	if b.err != nil {
		return "", nil, false, b.err
	}
	out := HandoffLinks{Project: ssoProject, Repository: "acme/web"}
	for _, n := range a["issues"].([]int) {
		out.Issues = append(out.Issues, HandoffLinkIssue{Issue: n, Link: b.links[n]})
	}
	raw, _ := json.Marshal(out)
	return "", raw, false, nil
}

func filedResult(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	out, err := mcpwire.ToolResult(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func lastText(t *testing.T, out any) string {
	t.Helper()
	content, _ := out.(map[string]any)["content"].([]map[string]string)
	if len(content) == 0 {
		t.Fatalf("no content: %v", out)
	}
	return content[len(content)-1]["text"]
}

func TestStampProjectLinks(t *testing.T) {
	one := "https://github.com/acme/web/issues/7"
	two := []FiledIssue{{Index: 1, URL: "https://github.com/acme/web/issues/7", Issue: 7}, {Index: 2, URL: "https://github.com/acme/web/issues/8", Issue: 8, DependsOn: []int{7}}}
	for _, tc := range []struct {
		name      string
		broker    *linkBroker
		result    map[string]any
		wantAsked []int
		wantLink  string   // structuredContent's link
		wantEach  []string // each of issues' link, for a whole plan
		wantText  string   // a fragment of the added text part
	}{
		{name: "one issue, linked", broker: &linkBroker{links: map[int]string{7: ProjectLinked}},
			result: map[string]any{"filed": true, "url": one, "started": true}, wantAsked: []int{7},
			wantLink: ProjectLinked, wantText: "project: linked under acme/platform#412."},
		{name: "one issue, the broker says the link failed", broker: &linkBroker{links: map[int]string{7: ProjectLinkFailed}},
			result: map[string]any{"filed": true, "url": one, "started": false}, wantAsked: []int{7},
			wantLink: ProjectLinkFailed, wantText: "project_link_failed: filed, but not linked under acme/platform#412: " + one},
		{name: "a whole plan, one of two linked", broker: &linkBroker{links: map[int]string{7: ProjectLinked, 8: ProjectLinkFailed}},
			result:    map[string]any{"filed": true, "url": one, "issues": slices.Clone(two), "started": true},
			wantAsked: []int{7, 8}, wantLink: ProjectLinked, wantEach: []string{ProjectLinked, ProjectLinkFailed},
			wantText: "https://github.com/acme/web/issues/8. Tell the developer to add each as a sub-issue of https://github.com/acme/platform/issues/412"},
		{name: "the broker cannot be reached: every issue reads as not linked", broker: &linkBroker{err: errors.New("down")},
			result:    map[string]any{"filed": true, "url": one, "issues": slices.Clone(two), "started": true},
			wantAsked: []int{7, 8}, wantLink: ProjectLinkFailed, wantEach: []string{ProjectLinkFailed, ProjectLinkFailed},
			wantText: "project_link_failed:"},
		{name: "a URL that is no issue of the repository is not linked, and nothing is asked", broker: &linkBroker{},
			result:   map[string]any{"filed": true, "url": "https://github.com/other/x/issues/7", "started": false},
			wantLink: ProjectLinkFailed, wantText: "project_link_failed:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := stampProjectLinks(t.Context(), tc.broker.call, "h1", "acme/web", ssoProject, filedResult(t, tc.result))
			sc := out.(map[string]any)["structuredContent"].(map[string]any)
			if sc["link"] != tc.wantLink || sc["project"] != ssoProject {
				t.Fatalf("link %v, project %v", sc["link"], sc["project"])
			}
			var asked []int
			if len(tc.broker.asked) == 1 {
				asked = tc.broker.asked[0]["issues"].([]int)
				if tc.broker.asked[0]["id"] != "h1" {
					t.Fatalf("asked %v", tc.broker.asked[0])
				}
			}
			if !slices.Equal(asked, tc.wantAsked) {
				t.Fatalf("asked %v, want %v", asked, tc.wantAsked)
			}
			if tc.wantEach != nil {
				var each []string
				for _, is := range sc["issues"].([]FiledIssue) {
					each = append(each, is.Link)
				}
				if !slices.Equal(each, tc.wantEach) {
					t.Fatalf("each %v, want %v", each, tc.wantEach)
				}
			}
			if text := lastText(t, out); !strings.Contains(text, tc.wantText) || strings.Contains(text, ssoProject.Title) {
				t.Fatalf("text %q, want %q and never the title", text, tc.wantText)
			}
		})
	}
}

func TestStampProjectLinksLeavesOtherResultsAlone(t *testing.T) {
	b := &linkBroker{}
	notFiled := filedResult(t, map[string]any{"filed": false, "why": "the developer did not confirm (decline)"})
	refused := mcpwire.ToolError("not_filed: gh is not logged in")
	filed := filedResult(t, map[string]any{"filed": true, "url": "https://github.com/acme/web/issues/7"})
	for name, tc := range map[string]struct {
		project *HandoffProject
		out     any
	}{
		"nothing was filed":          {ssoProject, notFiled},
		"a refusal":                  {ssoProject, refused},
		"a handoff with no project":  {nil, filed},
		"a result that is not a map": {ssoProject, "text"},
	} {
		before, _ := json.Marshal(tc.out)
		got := stampProjectLinks(t.Context(), b.call, "h1", "acme/web", tc.project, tc.out)
		if after, _ := json.Marshal(got); string(after) != string(before) {
			t.Errorf("%s: changed to %s", name, after)
		}
	}
	if len(b.asked) != 0 {
		t.Fatalf("asked the broker %d times", len(b.asked))
	}
}

func TestHandoffLinksLink(t *testing.T) {
	l := HandoffLinks{Issues: []HandoffLinkIssue{{Issue: 7, Link: ProjectLinked}, {Issue: 8, Link: ProjectLinkFailed}, {Issue: 9, Link: "anything"}}}
	for issue, want := range map[int]string{7: ProjectLinked, 8: ProjectLinkFailed, 9: ProjectLinkFailed, 10: ProjectLinkFailed, 0: ProjectLinkFailed} {
		if got := l.Link(issue); got != want {
			t.Errorf("issue %d: %q, want %q", issue, got, want)
		}
	}
}

func TestHandoffsProjectArgument(t *testing.T) {
	tool := map[string]any{"inputSchema": map[string]any{"properties": map[string]any{
		"text": map[string]any{"type": "string"}, "project": map[string]any{"type": "string"}}}}
	guideHandoffEntry(tool)
	props := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if d, _ := props["project"].(map[string]any)["description"].(string); !strings.Contains(d, "only when the developer named a project") {
		t.Fatalf("project is described as %q", d)
	}
	// A model that sends the project again with its answer is answering: the broker keeps the stored one.
	args := map[string]any{"id": "h1", "answer": "yes", "project": "acme/platform#412"}
	if !tidyHandoffArgs(args) {
		t.Fatal("a continuation with project was left as it came")
	}
	if _, ok := args["project"]; ok {
		t.Fatalf("project survives beside an id: %v", args)
	}
}
```

Append to `internal/maku/start_test.go`:

```go
func TestStartLinksTheFiledIssueUnderTheProject(t *testing.T) {
	p := planFixture(t, "single")
	project := map[string]any{"id": "k3f7a2qz", "title": "SSO for tenants", "url": "https://github.com/Smana/a/issues/412",
		"repository": "Smana/a", "issue": 412}
	for _, tc := range []struct {
		name     string
		link     string
		wantText string
	}{
		{"linked", ProjectLinked, "project: linked under Smana/a#412."},
		{"the link failed: the issue stays filed", ProjectLinkFailed, "project_link_failed: filed, but not linked under Smana/a#412"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hb := newHandoffBroker(t, func(_ int, _ map[string]any) map[string]any {
				res := handoffCheckedResult(t, p, true, []string{"standard"})
				res["structuredContent"].(map[string]any)["project"] = project
				return res
			})
			hb.link = func(map[string]any) map[string]any {
				return map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "#7: " + tc.link}},
					"structuredContent": map[string]any{"project": project, "repository": p.Repository,
						"issues": []any{map[string]any{"issue": 7, "link": tc.link}}},
				}
			}
			hb.rooms = []map[string]any{{"id": "3kq7x2ma", "repository": p.Repository, "issue": 7}}
			f := &filing{url: "https://github.com/" + p.Repository + "/issues/7"}
			s := handoffSession(t, hb, true, f, &labeling{}, &labeling{})

			s.send(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
				"params": map[string]any{"name": mcpwire.Start, "arguments": map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaa"}}})
			ask := s.next(t)
			if msg, _ := ask["params"].(map[string]any)["message"].(string); !strings.Contains(msg, "linked under the project Smana/a#412") ||
				strings.Contains(msg, "SSO for tenants") {
				t.Fatalf("the form does not name the project by its umbrella alone:\n%s", msg)
			}
			s.send(t, map[string]any{"jsonrpc": "2.0", "id": ask["id"], "result": map[string]any{
				"action": "accept", "content": map[string]any{"file": true, "start": true}}})
			res := s.next(t)
			result := res["result"].(map[string]any)
			sc := result["structuredContent"].(map[string]any)
			if sc["filed"] != true || sc["link"] != tc.link || sc["project"].(map[string]any)["url"] != "https://github.com/Smana/a/issues/412" {
				t.Fatalf("structuredContent = %v", sc)
			}
			content := result["content"].([]any)
			if last := content[len(content)-1].(map[string]any)["text"].(string); !strings.Contains(last, tc.wantText) {
				t.Fatalf("last text %q, want %q", last, tc.wantText)
			}
			var asked map[string]any
			for _, c := range hb.seenCalls() {
				if c.Name == "handoff_link" {
					asked = c.Args
				}
			}
			if asked["id"] != "aaaaaaaaaaaaaaaaaaaaaaaaaa" || fmt.Sprint(asked["issues"]) != "[7]" {
				t.Fatalf("handoff_link was asked %v", asked)
			}
			if len(f.calls) != 1 {
				t.Fatalf("filed %d issues, want 1", len(f.calls))
			}
		})
	}
}
```

In the same file, give the test broker a `handoff_link` answer. Add a field to `handoffBroker`:

```go
	// link answers handoff_link when set; unset, the tool answers an empty result.
	link func(args map[string]any) map[string]any
```

and a case to the `switch c.Name` of `newHandoffBroker`, before `default`:

```go
			case "handoff_link":
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "{}"}}, "structuredContent": map[string]any{}}
				if hb.link != nil {
					res = hb.link(c.Arguments)
				}
```

In `internal/maku/toollist_test.go`, in `TestReplacedToolsAreGone`, add `"handoff_link"` to the list of names:

```go
	for _, name := range []string{"issue_file", "need_answer", "room_wait", "handoff_check", "handoff_link", "task_note", "task_cancel"} {
```

Append to `internal/maku/skill/skill_test.go`:

```go
// The skill says when to pass project, and that a failed link leaves the issue filed.
func TestTheSkillNamesTheProjectArgument(t *testing.T) {
	flat := strings.Join(strings.Fields(SkillText(t)), " ")
	for _, want := range []string{"only when the developer names a maku project", "pass `project`", "`project_link_failed`"} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md lacks %q", want)
		}
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestStampProjectLinks|TestHandoffLinksLink|TestHandoffsProjectArgument|TestStartLinksTheFiledIssue|TestReplacedToolsAreGone' ./internal/maku/ ; go test -race -count=1 -run TestTheSkillNamesTheProjectArgument ./internal/maku/skill/`
Expected: the first FAILS to build, `undefined: HandoffProject`; the second FAILS, `SKILL.md lacks ...`.

- [ ] **Step 3: Write `internal/maku/projectlink.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// HandoffProject is the maku project a handoff files into, as the broker's results name it.
// Title is GitHub's text: print it through SafeText, and never put it in a tool's text.
type HandoffProject struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
}

// Ref is the project's umbrella issue as owner/name#N, on one line.
func (p HandoffProject) Ref() string { return OneLine(p.Repository) + "#" + strconv.Itoa(p.Issue) }

// A filed issue's link under its handoff's project, as every result says it.
const (
	ProjectLinked     = "linked"
	ProjectLinkFailed = "project_link_failed"
)

// HandoffLinkIssue is one issue's link under the project.
type HandoffLinkIssue struct {
	Issue int    `json:"issue"`
	Link  string `json:"link"`
}

// HandoffLinks is the broker's answer to handoff_link and to POST /api/handoffs/{id}/links.
type HandoffLinks struct {
	Project    *HandoffProject    `json:"project"`
	Repository string             `json:"repository"`
	Issues     []HandoffLinkIssue `json:"issues"`
}

// Link is issue's link: ProjectLinked only when the broker said so, ProjectLinkFailed for an
// issue it did not answer for or any other word.
func (l HandoffLinks) Link(issue int) string {
	for _, is := range l.Issues {
		if is.Issue == issue && is.Link == ProjectLinked {
			return ProjectLinked
		}
	}
	return ProjectLinkFailed
}

// brokerCall is Relay.callBroker's shape: one of the broker's tools, called as the developer.
type brokerCall func(ctx context.Context, tool string, args any) (text string, structured json.RawMessage, isError bool, err error)

// stampProjectLinks asks the broker to show what start just filed under the handoff's project,
// and says so in the result: link on the result and on each issue of a whole plan, the project,
// and one more text part for the model. The issues stay filed whatever the answer: a broker that
// cannot be reached reads as project_link_failed on each. A result that filed nothing, and a
// handoff with no project, pass through as they came. The text names the project by its umbrella
// reference and URL, never by its title.
func stampProjectLinks(ctx context.Context, call brokerCall, id, repo string, project *HandoffProject, out any) any {
	res, ok := out.(map[string]any)
	if project == nil || !ok {
		return out
	}
	sc, ok := res["structuredContent"].(map[string]any)
	if !ok || sc["filed"] != true {
		return out
	}
	entries, _ := sc["issues"].([]FiledIssue)
	url, _ := sc["url"].(string)
	var numbers []int
	for _, e := range entries {
		if e.Issue > 0 {
			numbers = append(numbers, e.Issue)
		}
	}
	single := 0
	if len(entries) == 0 {
		if n, err := issueNumber(url, repo); err == nil {
			single, numbers = n, []int{n}
		}
	}
	var links HandoffLinks
	if len(numbers) > 0 {
		if _, structured, isErr, err := call(ctx, "handoff_link", map[string]any{"id": id, "issues": numbers}); err == nil && !isErr {
			_ = json.Unmarshal(structured, &links) // unreadable: every issue reads as not linked
		}
	}
	var failed []string
	if len(entries) > 0 {
		stamped := slices.Clone(entries)
		for i := range stamped {
			if stamped[i].Link = links.Link(stamped[i].Issue); stamped[i].Link != ProjectLinked {
				failed = append(failed, OneLine(stamped[i].URL))
			}
		}
		sc["issues"], sc["link"] = stamped, stamped[0].Link
	} else {
		link := links.Link(single)
		if sc["link"] = link; link != ProjectLinked {
			failed = append(failed, OneLine(url))
		}
	}
	sc["project"] = project
	line := "project: linked under " + project.Ref() + "."
	if len(failed) > 0 {
		line = ProjectLinkFailed + ": filed, but not linked under " + project.Ref() + ": " + strings.Join(failed, ", ") +
			". Tell the developer to add each as a sub-issue of " + OneLine(project.URL) + " on GitHub. Do not file again."
	}
	content, _ := res["content"].([]map[string]string)
	res["content"] = append(slices.Clone(content), map[string]string{"type": "text", "text": line})
	return res
}
```

- [ ] **Step 4: Call it from `start`, and describe the argument**

In `internal/maku/start.go`:

Add a field at the end of `FiledIssue`:

```go
	// Link is the issue's link under the handoff's project: linked or project_link_failed.
	// Absent when the handoff names no project.
	Link string `json:"link,omitempty"`
```

Add a field to `handoffCheckShape`, after `WholePlans`:

```go
	Project         *HandoffProject  `json:"project,omitempty"`
```

In `startTool`, right after the `if n := len(checked.view.Issues); n > 1 { ... }` block that follows `meta := renderStartCard(checked, defaultWF, allChoices)`:

```go
	if p := checked.Project; p != nil {
		meta += "Each issue is then linked under the project " + p.Ref() + ".\n\n"
	}
```

and replace the three returns at the end of `startTool` that follow a filing. The whole plan:

```go
	if checked.WholePlans && len(checked.view.Issues) > 1 {
		return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project,
			r.fileWholePlan(ctx, checked, draft, offer, startNow, chosen, workflowIgnored))
	}
```

the issue filed and not started (the `out, _ := mcpwire.ToolResult(m)` / `return out` pair inside `if !offer || !startNow {`):

```go
		out, _ := mcpwire.ToolResult(m)
		return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project, out)
```

and the last line of the function:

```go
	return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project,
		r.startFromHandoff(ctx, draft.Repo, url, checked.governed().planLabels(), workflowIgnored))
```

In `internal/maku/handoffnext.go`, add an entry to `handoffArgHelp`:

```go
	"project":    "A maku project's id, owner/name#N or its umbrella issue's URL, only when the developer named a project to file this under. First call only.",
```

and `"project"` to `continuationOnly`:

```go
var continuationOnly = []string{"text", "issues", "repository", "context", "candidates", "evidence", "project"}
```

In `internal/maku/mcp.go`, refuse a model's direct call of the relay's own tool (`:240`):

```go
		if name == "handoff_check" || name == "handoff_link" || name == "task_note" || name == toolTaskCancel { // the relay's own, after their forms
```

- [ ] **Step 5: Add the paragraph to the skill**

In `internal/maku/skill/maku-handoff/SKILL.md`, insert these four lines right before the line `## Follow it` (the file goes from 87 to 91 lines; `TestTheSkillStaysShort` allows 94):

```markdown
**Into a project:** only when the developer names a maku project, pass `project` (its id,
`owner/name#N` or the umbrella issue's URL) beside `text` or `issues` on the first `handoff` call.
`start` links each filed issue under it. On `project_link_failed` the issue is filed: show the line.

```

- [ ] **Step 6: Run the tests to verify they pass**

Run: `gofmt -l internal/maku/ && go test -race -count=1 ./internal/maku/... `
Expected: no file listed, then `ok` for `internal/maku` and `internal/maku/skill`.

- [ ] **Step 7: Commit**

```bash
git add internal/maku
git commit -m "feat(maku): link what start files under the handoff's project"
```

### Task 10: the project index and the Project line, as text

**Files:**
- Create: `internal/roomview/projects.go`, `internal/roomview/testdata/projects.md`, `internal/roomview/testdata/projects.txt` (both written by `-update-golden`)
- Test: `internal/roomview/projects_test.go`, `internal/roomview/card_test.go`
- Modify: `internal/roomview/card.go` (`facts`, `:259-260`)

**Interfaces:**
- Consumes: `projectwire.Row`, `projectwire.Progress`, `projectwire.Ref` (phase 2, Task 1); `summary.Summary.Status.Project` (phase 2, Task 9); `clean`, `escapeTitle`, `code`, `writeTable`, `writeColumns`, `golden`, `card1`, `body`, `textOpts`, `assertInert` (existing).
- Produces: `roomview.Projects(w io.Writer, rows []projectwire.Row, o Options) error`; a `Project` row at the head of the card's facts, which `maku status` and the `task` tool's text both show.

A project's title is GitHub's text. Both views pass it through `clean` or `escapeTitle`, as a task's title is.

- [ ] **Step 1: Write the failing tests**

Create `internal/roomview/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
)

func projectRows() []projectwire.Row {
	return []projectwire.Row{
		{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412", Repository: "acme/platform", Issue: 412,
			State: "open", Repositories: 2, Progress: projectwire.Progress{Done: 3, Total: 7}, NeedsYou: 2, Open: 4},
		{ID: "n5h7c4sb", Title: "Billing export", URL: "https://github.com/acme/billing/issues/9", Repository: "acme/billing", Issue: 9,
			State: "open", Repositories: 1, Progress: projectwire.Progress{Done: 0, Total: 0}},
		{ID: "m4g7b3ra", Title: "Audit log", URL: "https://github.com/acme/platform/issues/300", Repository: "acme/platform", Issue: 300,
			State: "closed", Repositories: 1, Progress: projectwire.Progress{Done: 5, Total: 5}},
	}
}

func projects1(t *testing.T, rows []projectwire.Row, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := Projects(&b, rows, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProjectsGolden(t *testing.T) {
	md := projects1(t, projectRows(), Options{Format: Markdown, Now: now, Rooms: rooms})
	golden(t, "projects.md", md)
	golden(t, "projects.txt", projects1(t, projectRows(), textOpts(now)))
	assertInert(t, md, rooms, nil)
}

func TestProjectsView(t *testing.T) {
	text := projects1(t, projectRows(), textOpts(now))
	for _, want := range []string{
		"Projects · 2 open · 2 need you\n",
		"PROJECT", "REPOSITORIES", "PROGRESS", "NEEDS YOU", "OPEN", "ID",
		"SSO for tenants", "3/7", "k3f7a2qz",
		"Audit log (closed)", "5/5",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text view lacks %q:\n%s", want, text)
		}
	}
	if got := projects1(t, nil, textOpts(now)); got != "Projects · 0 open\n" {
		t.Fatalf("no project: %q", got)
	}
}

// A title is GitHub's text: it cannot break the table, start a link or carry a control sequence.
func TestProjectsViewKeepsATitleInert(t *testing.T) {
	rows := []projectwire.Row{{ID: "k3f7a2qz", Title: "a | b [x](https://evil.example) \x1b[2J<b>", State: "open"}}
	md := projects1(t, rows, Options{Format: Markdown, Now: now, Rooms: rooms})
	assertInert(t, md, rooms, nil)
	if text := projects1(t, rows, textOpts(now)); strings.ContainsRune(text, '\x1b') {
		t.Fatalf("the text view carries an escape sequence: %q", text)
	}
	if lines := strings.Split(strings.TrimRight(md, "\n"), "\n"); len(lines) != 5 {
		t.Fatalf("a hostile title changed the table's shape: %d lines\n%s", len(lines), md)
	}
}
```

Append to `internal/roomview/card_test.go`:

```go
func TestCardNamesTheRoomsProject(t *testing.T) {
	const sum = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"Implementing","project":{"id":"k3f7a2qz","title":"SSO for tenants"}},"needsYou":[],"actions":[],"cursor":"seq:9"}`
	text := card1(t, body(t, sum), textOpts(now))
	if !strings.Contains(text, "Project    SSO for tenants · k3f7a2qz\n") {
		t.Fatalf("the card lacks its Project line:\n%s", text)
	}
	md := card1(t, body(t, sum), Options{Format: Markdown, Now: now, Rooms: rooms})
	if !strings.Contains(md, "| Project | SSO for tenants · k3f7a2qz |") {
		t.Fatalf("the Markdown card lacks its Project row:\n%s", md)
	}
	hostile := strings.Replace(sum, "SSO for tenants", `x | [y](https://evil.example) <b>`, 1)
	assertInert(t, card1(t, body(t, hostile), Options{Format: Markdown, Now: now, Rooms: rooms}), rooms, nil)
	if plain := card1(t, body(t, strings.Replace(sum, `"project":{"id":"k3f7a2qz","title":"SSO for tenants"},`, "", 1)), textOpts(now)); strings.Contains(plain, "Project") {
		t.Fatalf("a room in no project names one:\n%s", plain)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestProjects|TestCardNamesTheRoomsProject' ./internal/roomview/`
Expected: FAIL to build, `undefined: Projects`.

- [ ] **Step 3: Write `internal/roomview/projects.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
)

// Projects writes the project index, one row per project in the order GET /api/projects gave:
// its title, the repositories its visible members span, the closed members over the visible
// ones, what needs the caller, the open members, and last the id that --project takes. A title
// is GitHub's text and is made inert as a task's title is.
func Projects(w io.Writer, rows []projectwire.Row, o Options) error {
	md := o.Format == Markdown
	open, needs := 0, 0
	for _, r := range rows {
		if r.State != "closed" {
			open++
		}
		needs += r.NeedsYou
	}
	head := fmt.Sprintf("Projects · %d open", open)
	if md {
		head = fmt.Sprintf("**Projects** · %d open", open)
	}
	if needs > 0 {
		head += fmt.Sprintf(" · %d need you", needs)
	}
	var b strings.Builder
	b.WriteString(head + "\n")
	if len(rows) > 0 {
		b.WriteString("\n")
		cols := []string{"Project", "Repositories", "Progress", "Needs you", "Open", "ID"}
		table := make([][]string, 0, len(rows))
		for _, r := range rows {
			table = append(table, projectRow(r, md))
		}
		if md {
			writeTable(&b, cols, table)
		} else {
			writeColumns(&b, cols, table, o.Format == TextColor)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func projectRow(r projectwire.Row, md bool) []string {
	dash := "-"
	if md {
		dash = "—"
	}
	title := dash
	switch {
	case clean(r.Title) != "" && md:
		title = escapeTitle(r.Title, true)
	case clean(r.Title) != "":
		title = clean(r.Title)
	}
	if r.State == "closed" {
		title += " (closed)"
	}
	needs := dash
	if r.NeedsYou > 0 {
		needs = strconv.Itoa(r.NeedsYou)
	}
	id := clean(r.ID)
	if md {
		id = code(r.ID, true)
	}
	return []string{title, strconv.Itoa(r.Repositories), strconv.Itoa(r.Progress.Done) + "/" + strconv.Itoa(r.Progress.Total),
		needs, strconv.Itoa(r.Open), id}
}
```

- [ ] **Step 4: Add the Project row to the card**

In `internal/roomview/card.go`, in `facts`, right after `var rows [][2]string`:

```go
	// The project the room's issue belongs to, as this caller may see it. Its title is GitHub's text.
	if p := s.Status.Project; p != nil && clean(p.Title) != "" {
		rows = append(rows, [2]string{"Project", c.text(p.Title, c.md()) + " · " + c.token(p.ID, c.md())})
	}
```

- [ ] **Step 5: Write the two goldens, then read them**

Run: `go test ./internal/roomview -run TestProjectsGolden -update-golden`
Expected: `ok`, and two new files. Open `internal/roomview/testdata/projects.txt` and check it by eye against this shape (column widths are the writer's):

```text
Projects · 2 open · 2 need you

PROJECT             REPOSITORIES  PROGRESS  NEEDS YOU  OPEN  ID
SSO for tenants     2             3/7       2          4     k3f7a2qz
Billing export      1             0/0       -          0     n5h7c4sb
Audit log (closed)  1             5/5       -          0     m4g7b3ra
```

`projects.md` is the same rows as a Markdown table under `**Projects** · 2 open · 2 need you`, each id in a code span. No other golden changes: `git status --short internal/roomview/testdata` lists the two new files only.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `gofmt -l internal/roomview/ && go test -race -count=1 ./internal/roomview/`
Expected: no file listed, then `ok`. The existing card goldens are untouched: none of their summaries carries a project.

- [ ] **Step 7: Commit**

```bash
git add internal/roomview
git commit -m "feat(roomview): write the project index and a card's Project line"
```

### Task 11: `maku projects`, `--project`, and `maku start --project`

**Files:**
- Create: `internal/maku/projects.go`
- Test: `internal/app/maku_test.go`
- Modify: `internal/maku/client.go` (`RoomFilter` `:56-62`, `query` `:64-76`, `HandoffRequest` `:821-828`, `HandoffResponse` `:837-848`, `HandoffCheckResponse` `:866-885`, `HandoffStartIssue` `:896-901`, `HandoffStartResponse` `:904-911`), `internal/maku/needs.go` (`NeedsFilter` `:14-31`), `internal/app/maku.go` (`makuUsage` `:64-103`, the command list `:351`, `rooms` `:406-422`, `needs` `:953-993`, `start` `:1189-1362`, `startWholePlan` `:1366-1394`), `website/content/docs/reference/cli.md` (`:93-103`, `:224`, `:463`)

**Interfaces:**
- Consumes: `roomview.Projects` (Task 10); `projectwire.ParseSelector`, `projectwire.Row` (Task 1; phase 2, Task 1); `HandoffProject`, `HandoffLinks`, `ProjectLinked` (Task 9); `GET /api/projects` (phase 2, Task 4), `project=` on `/api/rooms` and `/api/needs` (Task 5), `project` on `POST /api/handoffs` (Task 6), `POST /api/handoffs/{id}/links` (Task 8).
- Produces: `maku projects [--closed] [--format md|text] [--json]`; `--project` on `maku rooms`, `maku needs` and `maku start`; `maku.ProjectsFilter{Closed bool; Format roomview.Format; JSON bool}`, `(Client).Projects(ctx, out, f) error`, `(Client).HandoffLink(ctx, id string, issues []int) (HandoffLinks, error)`; `RoomFilter.Project`, `NeedsFilter.Project`, `HandoffRequest.Project`, `HandoffResponse.Project`, `HandoffCheckResponse.Project`, `HandoffStartIssue.Link`, `HandoffStartResponse.Link`, `HandoffStartResponse.Project`.

`maku help` and the shell completions are read from `makuUsage`, so the usage text is the only list to edit (`internal/app/maku_help.go:22-36`, `internal/app/maku_completion_test.go:25-56`).

- [ ] **Step 1: Write the failing tests**

In `internal/app/maku_test.go`, give the test broker a project index. Add a field to `makuBroker`:

```go
	// projects answers GET /api/projects when set; empty is a broker with the view off (404).
	projects string
```

and a case to the `switch` that serves `/api/`, before `case r.URL.Path == "/api/rooms":`:

```go
			case r.URL.Path == "/api/projects":
				if b.projects == "" {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(b.projects))
```

Append to the same file:

```go
const projectIndex = `[{"id":"k3f7a2qz","title":"SSO for tenants\u001b[2J","url":"https://github.com/acme/platform/issues/412",` +
	`"repository":"acme/platform","issue":412,"state":"open","repositories":2,"progress":{"done":3,"total":7},"needsYou":2,"open":4}]`

func TestMakuProjects(t *testing.T) {
	b := newMakuBroker(t)
	b.projects = projectIndex
	r, out := configured(t, b)
	if err := r.Run(t.Context(), []string{"projects"}); err != nil {
		t.Fatal(err)
	}
	if b.query != "/api/projects?" {
		t.Fatalf("query %q", b.query)
	}
	for _, want := range []string{"Projects · 1 open · 2 need you", "PROJECT", "SSO for tenants", "3/7", "k3f7a2qz"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the index lacks %q:\n%s", want, out)
		}
	}
	if strings.ContainsRune(out.String(), '\x1b') {
		t.Fatalf("a title's escape sequence reached the terminal: %q", out)
	}

	out.Reset()
	if err := r.Run(t.Context(), []string{"projects", "--closed", "--json"}); err != nil {
		t.Fatal(err)
	}
	if b.query != "/api/projects?closed=1" || strings.TrimSpace(out.String()) != projectIndex {
		t.Fatalf("query %q, out %q", b.query, out)
	}

	b.projects = ""
	if err := r.Run(t.Context(), []string{"projects"}); err == nil || !strings.Contains(err.Error(), "human.projects.enabled") {
		t.Fatalf("the view off: %v", err)
	}
	if err := r.Run(t.Context(), []string{"projects", "extra"}); err == nil || !strings.Contains(err.Error(), "projects [--closed]") {
		t.Fatalf("an argument: %v", err)
	}
}

func TestMakuProjectFilters(t *testing.T) {
	b := newMakuBroker(t)
	r, _ := configured(t, b)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"rooms by id", []string{"rooms", "--project", "k3f7a2qz"}, "/api/rooms?project=k3f7a2qz"},
		{"rooms by the umbrella", []string{"rooms", "--project", "acme/platform#412", "--mine"}, "/api/rooms?mine=1&project=acme%2Fplatform%23412"},
		{"rooms by the umbrella's URL", []string{"rooms", "--project", "https://github.com/acme/platform/issues/412"},
			"/api/rooms?project=https%3A%2F%2Fgithub.com%2Facme%2Fplatform%2Fissues%2F412"},
		{"needs by id", []string{"needs", "--project", "k3f7a2qz", "--since", "2026-12-16T10:00:00Z"}, "/api/needs?project=k3f7a2qz&since=2026-12-16T10%3A00%3A00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := r.Run(t.Context(), tc.args); err != nil {
				t.Fatal(err)
			}
			if b.query != tc.want {
				t.Fatalf("query %q, want %q", b.query, tc.want)
			}
		})
	}
	for _, cmd := range []string{"rooms", "needs"} {
		b.query = ""
		err := r.Run(t.Context(), []string{cmd, "--project", "SSO for tenants"})
		if err == nil || !strings.Contains(err.Error(), "--project") || b.query != "" {
			t.Fatalf("%s with a spelling that is none: %v, query %q", cmd, err, b.query)
		}
	}
}

func TestTerminalStartFilesIntoAProject(t *testing.T) {
	const project = `"project":{"id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412}`
	for _, tc := range []struct {
		name string
		link string
		want string
	}{
		{"linked", "linked", "Linked https://github.com/acme/web/issues/42 under acme/platform#412"},
		{"the link failed: the issue stays filed", "project_link_failed",
			"Not linked (project_link_failed): add https://github.com/acme/web/issues/42 as a sub-issue of https://github.com/acme/platform/issues/412 by hand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMakuBroker(t)
			var paths []string
			var bodies []map[string]any
			b.handoff = func(path string, raw []byte) (int, string) {
				paths = append(paths, path)
				var m map[string]any
				_ = json.Unmarshal(raw, &m)
				bodies = append(bodies, m)
				switch path {
				case "/api/handoffs":
					return http.StatusOK, `{"apiVersion":"handoff/v1","id":"h1234567890","text":"Handoff h1234567890","ready":true,"workflow":"standard","budget":5.10,` +
						`"repository":"acme/web","title":"docs: fix dead install link","body":"## What is wrong\nDead link.",` + project + `}`
				case "/api/handoffs/h1234567890/check":
					return http.StatusOK, `{"id":"h1234567890","hash":"sha256:` + strings.Repeat("a", 64) + `","canStart":true,"linked":true,"workflow":"standard",` +
						`"repository":"acme/web","title":"docs: fix dead install link","body":"## What is wrong\nDead link.",` + project + `,` +
						`"activeChoice":{"name":"standard","ceilingUSD":5.10,"path":["implementer","reviewer","CI","merge gate"]},` +
						`"plan":{"repository":"acme/web","budget":{"ceilingUSD":5.10},"issues":[{"index":1,"title":"docs: fix dead install link","body":"## What is wrong\nDead link."}]}}`
				case "/api/handoffs/h1234567890/links":
					return http.StatusOK, `{` + project + `,"repository":"acme/web","issues":[{"issue":42,"link":"` + tc.link + `"}]}`
				}
				return http.StatusNotFound, `{"error":"not_found"}`
			}
			r, out := configured(t, b)
			r.Ask = func(string) (bool, error) { return true, nil }
			r.FileIssue = func(_ context.Context, repo, _, _ string) (string, error) {
				return "https://github.com/" + repo + "/issues/42", nil
			}
			r.AddLabel = func(context.Context, string, int, string) error { return nil }
			r.LabelIssue = func(context.Context, string, int, string) error { return nil }

			if err := r.Run(t.Context(), []string{"start", "--project", "acme/platform#412", "fix the dead install link"}); err != nil {
				t.Fatalf("maku start: %v", err)
			}
			if want := []string{"/api/handoffs", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/links"}; !slices.Equal(paths, want) {
				t.Fatalf("paths %v, want %v", paths, want)
			}
			if bodies[0]["project"] != "acme/platform#412" || fmt.Sprint(bodies[2]["issues"]) != "[42]" {
				t.Fatalf("bodies %v", bodies)
			}
			for _, want := range []string{"Project: SSO for tenants (acme/platform#412)", tc.want, "Filed and started https://github.com/acme/web/issues/42"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("the output lacks %q:\n%s", want, out)
				}
			}
		})
	}

	b := newMakuBroker(t)
	r, _ := configured(t, b)
	if err := r.Run(t.Context(), []string{"start", "--project", "SSO for tenants", "fix the dead install link"}); err == nil ||
		!strings.Contains(err.Error(), "--project") {
		t.Fatalf("a spelling that is none: %v", err)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestMakuProjects|TestMakuProjectFilters|TestTerminalStartFilesIntoAProject' ./internal/app/`
Expected: FAIL, `unknown command "projects"` and `flag provided but not defined: -project`.

- [ ] **Step 3: Write `internal/maku/projects.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
)

// ProjectsFilter is how `maku projects` asks and prints.
type ProjectsFilter struct {
	Closed bool            // the closed projects too
	Format roomview.Format // how the index is written; callers set it
	JSON   bool            // print the broker's rows unchanged
}

// Projects prints GET /api/projects: the projects the developer may see, as roomview.Projects
// writes them, or with f.JSON the broker's rows as sent. A broker with the Projects view off
// answers 404, which is said in words.
func (c Client) Projects(ctx context.Context, out io.Writer, f ProjectsFilter) error {
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	q := ""
	if f.Closed {
		q = "closed=1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/projects"+withQuery(q), nil)
	if err != nil {
		return err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return fmt.Errorf("projects: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return errors.New("projects: the broker serves no /api/projects: human.projects.enabled is off, or the broker predates projects")
	default:
		return c.refused("projects", resp)
	}
	body, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return fmt.Errorf("projects: %w", err)
	}
	var rows []projectwire.Row
	if err := json.Unmarshal(body, &rows); err != nil { // before --json prints it: a garbled body is an error
		return fmt.Errorf("projects: %w", err)
	}
	if f.JSON {
		_, err = fmt.Fprintln(out, string(body))
	} else {
		err = roomview.Projects(out, rows, roomview.Options{Format: f.Format, Now: time.Now(), Rooms: c.URL})
	}
	if err != nil {
		return err
	}
	c.hint(resp.Header.Get("X-Rooms-Access"))
	return nil
}

// HandoffLink is POST /api/handoffs/{id}/links: show issues, filed by the developer's gh on the
// handoff's repository, under the handoff's project.
func (c Client) HandoffLink(ctx context.Context, id string, issues []int) (HandoffLinks, error) {
	var out HandoffLinks
	err := c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/links", struct {
		Issues []int `json:"issues"`
	}{issues}, &out)
	return out, err
}
```

- [ ] **Step 4: Carry `project` on the client's types**

In `internal/maku/client.go`:

Add a field to `RoomFilter`, after `Repo`:

```go
	Project       string // a project's id, owner/name#N or its umbrella issue's URL
```

and to `RoomFilter.query`, before `return q.Encode()`:

```go
	if f.Project != "" {
		q.Set("project", f.Project)
	}
```

Add to `HandoffRequest`:

```go
	Project    string              `json:"project,omitempty"`
```

Add to `HandoffResponse` and to `HandoffCheckResponse`:

```go
	// Project is the maku project the handoff files into; absent when it names none.
	Project *HandoffProject `json:"project,omitempty"`
```

Add to `HandoffStartIssue`:

```go
	Link   string   `json:"link,omitempty"`
```

and to `HandoffStartResponse`:

```go
	Link       string              `json:"link,omitempty"`
	Project    *HandoffProject     `json:"project,omitempty"`
```

In `internal/maku/needs.go`, replace `NeedsFilter`'s fields and add the query parameter:

```go
type NeedsFilter struct {
	Since, Room, Repo string
	Project           string // a project's id, owner/name#N or its umbrella issue's URL
}
```

```go
	if f.Project != "" {
		q.Set("project", f.Project)
	}
```

- [ ] **Step 5: Add the command and the flags**

In `internal/app/maku.go` (add `"github.com/Smana/maku/internal/projectwire"` to its imports):

Append a helper near `validSince`:

```go
// projectFlag refuses a --project value that is none of a project's three spellings, before any
// request: the broker would answer it with an empty list, which reads as a quiet project.
func projectFlag(cmd, v string) error {
	if v == "" {
		return nil
	}
	if _, err := projectwire.ParseSelector(v); err != nil {
		return fmt.Errorf("%s: --project %q is not a project's id, owner/name#N or its umbrella issue's URL (maku projects lists them)", cmd, maku.SafeText(v))
	}
	return nil
}
```

Add `"projects"` to the list of commands that need a configured client (`:351`), after `"rooms"`:

```go
	case "login", "token", "rooms", "projects", "needs", "status", "why", "changes", "checkout", "coordination", "watch", "post", "queue", "cancel", "start", "retry", "answer", "split", "plan", "stages", "workflow", "routine", "learning", "fork", "run", "doctor", "mcp":
```

In the `rooms` case, add the flag after `--repo`, refuse a bad value before the call, and name the flag in the usage error:

```go
		fs.StringVar(&f.Project, "project", "", "only the rooms of this project's issues: its id, owner/name#N or its umbrella issue's URL")
```

```go
		if err != nil || len(pos) != 0 {
			return fmt.Errorf("rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--all] [--format md|text] [--json]: %w", errors.Join(err, errors.New("no arguments")))
		}
		if err := projectFlag("rooms", f.Project); err != nil {
			return err
		}
```

Add a case right after the `rooms` case:

```go
	case "projects":
		fs := flag.NewFlagSet("projects", flag.ContinueOnError)
		var f maku.ProjectsFilter
		fs.BoolVar(&f.Closed, "closed", false, "the closed projects too")
		fs.BoolVar(&f.JSON, "json", false, "print the broker's rows as is")
		format := fs.String("format", "", "md or text")
		pos, err := flags(fs, args)
		if err != nil || len(pos) != 0 {
			return fmt.Errorf("projects [--closed] [--format md|text] [--json]: %w", errors.Join(err, errors.New("no arguments")))
		}
		if f.Format, err = viewFormat(r.Out, *format); err != nil {
			return err
		}
		return c.Projects(ctx, r.Out, f)
```

In `needs`: replace `needsUsage`, add the flag after `--repo`, refuse a bad value after the format check, and pass it on:

```go
const needsUsage = "needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--format md|text] [--json]"
```

```go
	project := fs.String("project", "", "only what waits in this project's rooms: its id, owner/name#N or its umbrella issue's URL")
```

```go
	if err := projectFlag("needs", *project); err != nil {
		return err
	}
```

```go
	page, err := c.Needs(ctx, maku.NeedsFilter{Since: *since, Room: *room, Repo: *repo, Project: *project})
```

In `start`: add the flag after `--repository`, name it in the usage error, refuse a bad value, and send it:

```go
	project := fs.String("project", "", "file the issues under this project: its id, owner/name#N or its umbrella issue's URL")
```

```go
		return fmt.Errorf(`start [--repository owner/name] [--project <project>] [--workflow <name>] [--plan-first] [--without-lessons] "<request>": %w`,
			errors.Join(err, errors.New("a request sentence is required")))
```

```go
	if err := projectFlag("start", *project); err != nil {
		return err
	}

	h, err := c.Handoff(ctx, maku.HandoffRequest{Text: requestText, Repository: *repo, Project: *project})
```

Print the project before the question `File and start? [y/N]`, right before `ask := r.asker()`:

```go
	if p := checked.Project; p != nil {
		_, _ = fmt.Fprintf(r.Out, "\nProject: %s (%s): each issue is linked under it once filed.\n", maku.SafeText(p.Title), p.Ref())
	}
```

In the `--without-lessons` branch, say each issue's link. Replace the two printing blocks after `if serr != nil { return serr }` with:

```go
		if len(started.Issues) > 1 {
			for _, it := range started.Issues {
				_, _ = fmt.Fprintf(r.Out, "Filed %s\n", maku.SafeText(it.URL))
				r.printProjectLink(started.Project, it.URL, it.Link)
			}
			_, err = fmt.Fprintf(r.Out, "Started %d issues\n", len(started.Issues))
			return err
		}
		r.printProjectLink(started.Project, started.URL, started.Link)
		_, err = fmt.Fprintf(r.Out, "Filed and started %s\n", maku.SafeText(started.URL))
		return err
```

Pass the link step to the whole plan, and link the single issue right after `gh` filed it. Replace

```go
	if whole {
		return r.startWholePlan(ctx, checked, repoName, fileIssue, addLabel, labelIssue)
	}
	issueURL, err := fileIssue(ctx, repoName, checked.Title, checked.Body)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
```

with

```go
	link := func(urls []string) { r.linkToProject(ctx, c, h.ID, checked.Project, repoName, urls) }
	if whole {
		return r.startWholePlan(ctx, checked, repoName, fileIssue, addLabel, labelIssue, link)
	}
	issueURL, err := fileIssue(ctx, repoName, checked.Title, checked.Body)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	link([]string{issueURL})
```

In `startWholePlan`, add the parameter and call it once the filed issues are printed, whether or not a later one failed:

```go
func (r Maku) startWholePlan(ctx context.Context, checked maku.HandoffCheckResponse, repo string,
	fileIssue maku.IssueFiler, addLabel, labelIssue maku.Labeler, link func(urls []string)) error {
	filed, err := maku.HandoffFileWholePlan(ctx, checked, repo, fileIssue)
	urls := make([]string, 0, len(filed))
	for _, f := range filed {
		_, _ = fmt.Fprintf(r.Out, "Filed %s\n", maku.SafeText(f.URL))
		urls = append(urls, f.URL)
	}
	link(urls)
```

and append the two helpers after `startWholePlan`:

```go
// linkToProject asks the broker to show the issues gh just filed under the handoff's project,
// and prints each one's link. With no project it does nothing. An issue stays filed whatever the
// answer: a broker that cannot be reached reads as not linked.
func (r Maku) linkToProject(ctx context.Context, c maku.Client, id string, project *maku.HandoffProject, repo string, urls []string) {
	if project == nil || len(urls) == 0 {
		return
	}
	numbers := make([]int, 0, len(urls))
	for _, u := range urls {
		if n, err := maku.IssueNumber(u, repo); err == nil {
			numbers = append(numbers, n)
		}
	}
	var links maku.HandoffLinks
	if len(numbers) > 0 {
		links, _ = c.HandoffLink(ctx, id, numbers) // an error leaves every issue reading as not linked
	}
	for _, u := range urls {
		n, _ := maku.IssueNumber(u, repo)
		r.printProjectLink(project, u, links.Link(n))
	}
}

// printProjectLink says whether one filed issue is linked under project, and how to link it by
// hand when it is not. With no project it prints nothing.
func (r Maku) printProjectLink(project *maku.HandoffProject, issueURL, link string) {
	if project == nil {
		return
	}
	if link == maku.ProjectLinked {
		_, _ = fmt.Fprintf(r.Out, "Linked %s under %s\n", maku.SafeText(issueURL), project.Ref())
		return
	}
	_, _ = fmt.Fprintf(r.Out, "Not linked (%s): add %s as a sub-issue of %s by hand\n", maku.ProjectLinkFailed,
		maku.SafeText(issueURL), maku.SafeText(project.URL))
}
```

In `makuUsage`, replace the `rooms`, `needs` and `start` synopsis lines, extend their descriptions, and add a `projects` block after the `rooms` block. Descriptions start at column 34, as the others do:

```text
  rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--all] [--format md|text] [--json]
                                  the rooms you can read, with each task's issue, title, phase and PR. --mine: the tasks of
                                  issues you filed or labelled, PRs you authored or review.
                                  --needs-me: an approval you could decide, a task held on your room,
                                  or a PR waiting for your merge. --all: the rooms that ended over a week ago too.
                                  --project: only the rooms of a project's issues, by its id, owner/name#N or its
                                  umbrella issue's URL
  projects [--closed] [--format md|text] [--json]
                                  the projects you can see: title, repositories, progress, what needs you, open
                                  issues, and the id --project takes. --closed: the closed projects too
  needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--format md|text] [--json]
                                  what needs you across every room you can read, in one order: the kind, what it
                                  asks, the one action and where it happens. --since: only what moved after that
                                  instant, as the cursor of your last call, which each call stores; --room,
                                  --repo and --project narrow it. It decides nothing: each action is a link
```

```text
  start [--repository owner/name] [--project <project>] [--workflow <name>] [--plan-first] [--without-lessons] "<request>"
                                  plan a task through the broker, print the workflow card and issue, ask File and start?
                                  [y/N], and file and label it with your gh; --workflow is a maintainer's;
                                  --project links each filed issue under that project's umbrella issue
```

- [ ] **Step 6: Run the tests to verify they pass**

Run: `gofmt -l internal/app/ internal/maku/ && go test -race -count=1 -run 'TestMaku|TestTerminalStart|TestHelp|TestEveryCommand|TestCompletion' ./internal/app/`
Expected: no file listed, then `ok`. `TestCompletionCoversTheUsage` finds `projects`, `--project` and `--closed` in each shell's script with no other change: the scripts are read from the usage.

- [ ] **Step 7: Update the CLI reference**

In `website/content/docs/reference/cli.md`, the command table's rows are single long lines: find each with `grep -n`, and if a substring below does not match, the row changed: make the same change by meaning.

(a) In the `rooms` row, replace the command cell

```markdown
| `rooms [--repo owner/name] [--mine] [--needs-me] [--all] [--format md\|text] [--json]` |
```

with

```markdown
| `rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--all] [--format md\|text] [--json]` |
```

and append to the end of that row's description, before its closing ` |`:

```markdown
 `--project`: only the rooms of a [project]({{< relref "/docs/concepts/projects.md" >}})'s issues, named by its id, `owner/name#N` or its umbrella issue's URL; a value that is none of the three is refused before any request
```

(b) Add a row right after the `rooms` row:

```markdown
| `projects [--closed] [--format md\|text] [--json]` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) you can see, as a table: PROJECT (its title, `(closed)` after a closed one), REPOSITORIES, PROGRESS (closed issues over the ones you see), NEEDS YOU, OPEN and ID, the id `--project` takes. `--closed` adds the projects closed in the last 30 days; `--json` prints the broker's rows ([`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}})) as sent. When the broker has the Projects view off, it says so |
```

(c) In the `needs` row, replace `[--repo owner/name] [--format md\|text] [--json]` with `[--repo owner/name] [--project <project>] [--format md\|text] [--json]`, and append to its description, before the closing ` |`:

```markdown
 `--project` keeps what waits in one project's rooms, named as for `rooms`
```

(d) In the `start` row, replace `[--repository owner/name] [--workflow <name>]` with `[--repository owner/name] [--project <project>] [--workflow <name>]`, and append to its description, before the closing ` |`:

```markdown
 `--project` files the issues into a [project]({{< relref "/docs/use/repositories/projects.md" >}}): the broker checks the project before it plans, `Project: <title> (owner/name#N)` is printed above the question, and after each issue is filed it prints `Linked <url> under owner/name#N`, or `Not linked (project_link_failed)` with the umbrella issue to add it under by hand
```

(e) In the `status` row, append to its description, before the closing ` |`:

```markdown
 The card's `Project` line names the project the room's issue belongs to and its id, when you may see it
```

(f) In the MCP tools table of the same page, in the `start` row (`:224`), append to its description, before the closing ` |`:

```markdown
 When the handoff names a project, the result also carries `project` and `link` (`linked` or `project_link_failed`, on each of `issues` for a whole plan), and a last text line that says which issues to add under the umbrella issue by hand
```

(g) Under `## The maku-handoff skill` (`:463`), append one sentence to the section's first paragraph:

```markdown
It passes `project` to `handoff` only when the developer names a maku project.
```

(d) links the how-to page with no fragment: its section "File work into a project" is written by Task 13, and `task docs` refuses an anchor that does not exist yet. Task 13 adds `#file-work-into-a-project` to this link.

- [ ] **Step 8: Run the docs gate, then the whole gate, and open PR 3**

Run: `task docs`
Expected: exit 0.

Run: `task check`
Expected: exit 0.

```bash
git add internal/app internal/maku website/content/docs/reference/cli.md
git commit -m "feat(maku): add maku projects and --project to rooms, needs and start"
git push -u origin feat/projects-cli
gh pr create --title "feat(maku): projects in the CLI and in maku mcp" --body "$(cat <<'EOF'
## What

Phase 3 of Projects, slice 3 of 4.

- `maku projects [--closed] [--format md|text] [--json]`: the index as a table, titles made inert
  by `internal/roomview`.
- `--project <id | owner/name#N | umbrella URL>` on `maku rooms`, `maku needs` and `maku start`.
- `maku status` prints a `Project` line when the room's issue belongs to a project.
- `maku mcp`: `handoff` describes `project`; after `start` files with `gh` it asks the broker for
  the link and reports `link` per issue. `handoff_link` is the relay's own tool and is refused
  when called directly.
- The maku-handoff skill gains one paragraph on `project`.

## Testing

`task check`
EOF
)"
```

---

## PR 4: `feat/projects-web-newtask`

Every web commit rebuilds the committed bundle, so it passes `task ui:check`. Build before the tests: `web/test/assets.test.ts` compares `dist/assets/app.css` with a fresh build (phase 2, PR 3 does the same).

### Task 12: New task from the project page

**Files:**
- Modify: `web/src/newtask.ts` (types `:56-93`, `newTaskForm` `:245-570`), `web/src/view.ts` (`listRooms`, after `addTask.onclick`, `:440-453`; the import of `./newtask`), `web/src/projects.ts` (`mountProject`, phase 2, Task 12), `web/src/app.css` (after the `.new-task` rules, `:1537-1543`)
- Test: `web/test/newtask.test.ts`, `web/test/view.test.ts`, `web/test/projects.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `POST /api/handoffs` with `project`, and the `project` and `link` fields of its check and start answers (Tasks 6, 7); `GET /api/projects/{id}` (phase 2, Task 5); `mountProject`, `ProjectView`, the test helpers `fake`, `json`, `view`, `page` of `web/test/projects.test.ts` (phase 2, Task 12); `newTaskForm`, `listRooms`, `api`, `button`, `el`, `safeLink` (existing).
- Produces: `TaskProject{id, title}`, `setTaskProject(form, p: TaskProject | null)`, `prefillTaskProject(form, id, get)` exported from `web/src/newtask.ts`; the Rooms page opens the form on `/?new=1` and prefills the project from `into=<id>`; a `New task` link on an open project's page, `a.project-new-task[data-act="new-task"]`, to `/?new=1&into=<id>`.

The form gains no project picker. A project reaches it from the project page's link alone; the form shows it as one read-only line with a Remove control. The link shows for everyone who sees an open project: the page asks no second question about what the viewer may write, and a viewer who cannot add to the project reads the broker's `project_read_only` refusal in the form's notice at Plan, as any refusal is shown. `into` is not `project`: phase 2 reads `project=<id>` as the room list's filter.

- [ ] **Step 1: Write the failing tests**

Append to `web/test/newtask.test.ts` (and add `prefillTaskProject, setTaskProject` to its import from `../src/newtask`):

```ts
describe("New task into a project", () => {
  const project = { id: "k3f7a2qz", title: "<b>SSO</b> for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412 };
  const checked = (extra: Record<string, unknown> = {}) => ({
    id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, workflow: "standard",
    repository: "acme/web", title: "docs: fix dead install link", body: "## What is wrong\nDead link.",
    plan: { repository: "acme/web", budget: { ceilingUSD: 5.1 }, issues: [{ title: "docs: fix dead install link", body: "## What is wrong\nDead link." }] },
    ...extra,
  });
  // broker answers the three handoff routes; start is what POST /api/handoffs/h1/start returns.
  const broker = (calls: { url: string; body: Record<string, unknown> }[], check: unknown, start: unknown) =>
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {} });
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, workflow: "standard", repository: "acme/web", project });
      if (url === "/api/handoffs/h1/check") return jsonResp(check);
      if (url === "/api/handoffs/h1/start") return jsonResp(start, 201);
      return jsonResp({ error: "not_found" }, 404);
    });
  const plan = async (root: HTMLElement) => {
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "fix the dead install link";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
  };

  it("shows the project read-only, sends it with the plan and says where the issue is filed", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = broker(calls, checked({ project }),
      { repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42", viewer: "dev", link: "linked", project });
    const root = newTaskForm(get as unknown as typeof fetch);
    const line = root.querySelector(".new-task-project") as HTMLElement;
    expect(line.hidden).toBe(true);
    expect(root.querySelector('select[name="project"], input[name="project"]')).toBeNull(); // no picker

    setTaskProject(root, { id: project.id, title: project.title });
    expect(line.hidden).toBe(false);
    expect(line.textContent).toContain("Project: <b>SSO</b> for tenants"); // GitHub's text, as text
    expect(line.querySelector("b")).toBeNull();

    await plan(root);
    expect(calls[0]).toEqual({ url: "/api/handoffs", body: { text: "fix the dead install link", project: "k3f7a2qz" } });
    expect(root.querySelector(".new-task-project-note")?.textContent).toBe("The issue will be filed under the project <b>SSO</b> for tenants.");

    (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toContain("#42"));
    const note = root.querySelector(".new-task-filed-project") as HTMLElement;
    expect(note.textContent).toBe("Filed under the project <b>SSO</b> for tenants.");
    expect(note.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/platform/issues/412");
    expect(note.querySelector("b")).toBeNull();
  });

  it("names the issues of a whole plan that were not linked, and where to add them by hand", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const issues = [
      { index: 1, title: "web: slice 1", body: "## Goal\nOne." },
      { index: 2, title: "web: slice 2", body: "## Goal\nTwo.", dependsOn: [1] },
    ];
    const get = broker(calls, checked({ project, wholePlans: true, issues }), {
      repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42", viewer: "dev", link: "linked", project,
      issues: [
        { index: 1, issue: 42, url: "https://github.com/acme/web/issues/42", link: "linked" },
        { index: 2, issue: 43, url: "https://github.com/acme/web/issues/43", link: "project_link_failed" },
      ],
    });
    const root = newTaskForm(get as unknown as typeof fetch);
    setTaskProject(root, { id: project.id, title: project.title });
    await plan(root);
    expect(root.querySelector(".new-task-project-note")?.textContent).toBe("Each issue will be filed under the project <b>SSO</b> for tenants.");
    (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed-project")).not.toBeNull());
    const note = root.querySelector(".new-task-filed-project") as HTMLElement;
    expect(note.textContent).toBe("Not linked under the project: #43. Add it as a sub-issue of <b>SSO</b> for tenants on GitHub.");
    expect([...note.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
      "https://github.com/acme/web/issues/43", "https://github.com/acme/platform/issues/412"]);
  });

  it("Remove drops the project, and the plan is sent without it", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = broker(calls, checked(), { repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42" });
    const root = newTaskForm(get as unknown as typeof fetch);
    setTaskProject(root, { id: project.id, title: project.title });
    const remove = root.querySelector('button[data-act="remove-project"]') as HTMLButtonElement;
    expect(remove.type).toBe("button"); // never the form's submit
    remove.click();
    expect((root.querySelector(".new-task-project") as HTMLElement).hidden).toBe(true);
    await plan(root);
    expect(calls[0].body).toEqual({ text: "fix the dead install link" });
    expect(root.querySelector(".new-task-project-note")).toBeNull();
  });

  it("shows the broker's refusal of a project as any refusal, with no probe of its own", async () => {
    for (const [status, error, message] of [
      [409, "project_closed", "project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project"],
      [403, "project_read_only", "project_read_only: you can see this project but cannot add to it: you need write access to acme/platform"],
    ] as const) {
      const get = vi.fn(async () => jsonResp({ error, message }, status));
      const root = newTaskForm(get as unknown as typeof fetch);
      setTaskProject(root, { id: project.id, title: project.title });
      (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "fix the dead install link";
      (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
      await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(message));
      expect(get).toHaveBeenCalledTimes(1); // the plan request alone: nothing asks what the viewer may write
      expect((root.querySelector(".new-task-project") as HTMLElement).hidden).toBe(false); // Remove is still one click away
    }
  });

  it("prefills an open project the viewer may read, and says so when it cannot", async () => {
    const open = vi.fn(async (url: string) => (url === "/api/projects/k3f7a2qz" ? jsonResp({ ...project, state: "open" }) : jsonResp({}, 404)));
    const root = newTaskForm(open as unknown as typeof fetch);
    await prefillTaskProject(root, "k3f7a2qz", open as unknown as typeof fetch);
    expect(root.querySelector(".new-task-project")?.textContent).toContain("Project: <b>SSO</b> for tenants");

    for (const [name, get] of Object.entries({
      "a project that is gone": vi.fn(async () => jsonResp({ error: "no such project" }, 404)),
      "a closed project": vi.fn(async () => jsonResp({ ...project, state: "closed" })),
    })) {
      const form = newTaskForm(get as unknown as typeof fetch);
      await prefillTaskProject(form, "k3f7a2qz", get as unknown as typeof fetch);
      expect((form.querySelector(".new-task-project") as HTMLElement).hidden, name).toBe(true);
      expect(form.querySelector(".notice")?.textContent, name).toBe("That project is closed, or you cannot read it: this task will be filed under no project.");
    }

    const never = vi.fn(async () => jsonResp({}));
    const form = newTaskForm(never as unknown as typeof fetch);
    await prefillTaskProject(form, "../etc", never as unknown as typeof fetch);
    expect(never).not.toHaveBeenCalled(); // an id that is none asks nothing
  });
});
```

Append to `web/test/view.test.ts`, inside its `describe` of `listRooms` (it has `app`, `rows`, `isNav` and the `afterEach` that resets the URL):

```ts
  it("opens New task on ?new=1 and names the project of into=<id>", async () => {
    history.replaceState(null, "", "/?new=1&into=k3f7a2qz");
    const get = vi.fn(async (url: string) => {
      if (isNav(url)) return new Response("", { status: 404 });
      if (url === "/api/projects/k3f7a2qz") return new Response(JSON.stringify({ id: "k3f7a2qz", title: "SSO for tenants", state: "open" }), { status: 200 });
      return new Response(JSON.stringify(url.startsWith("/api/rooms") ? rows : {}), { status: 200 });
    });
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    const form = root.querySelector(".new-task") as HTMLElement;
    expect(form.hidden).toBe(false);
    expect(root.querySelector('button[data-act="new-task"]')?.getAttribute("aria-expanded")).toBe("true");
    await vi.waitFor(() => expect(form.querySelector(".new-task-project")?.textContent).toContain("Project: SSO for tenants"));
    // into is not the room list's filter: the list is not narrowed to the project.
    expect(get.mock.calls.map((c) => String(c[0])).some((u) => u.startsWith("/api/rooms") && u.includes("project="))).toBe(false);
  });
  it("leaves New task closed without ?new=1, and asks for no project", async () => {
    history.replaceState(null, "", "/?into=k3f7a2qz");
    const get = vi.fn(async (url: string) => isNav(url) ? new Response("", { status: 404 }) : new Response(JSON.stringify(rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    expect((root.querySelector(".new-task") as HTMLElement).hidden).toBe(true);
    expect(get.mock.calls.map((c) => String(c[0])).some((u) => u.startsWith("/api/projects"))).toBe(false);
  });
```

Append to `web/test/projects.test.ts`, inside the `describe` of `mountProject` (it has `page`, `view`, `fake` and `json` from phase 2, Task 12):

```ts
  // Shown to everyone who sees the project: the page reads GET /api/projects/{id} and nothing else.
  it("offers New task on an open project, linking to the Rooms page's form with the project named", async () => {
    const root = await page(json(view()));
    const link = root.querySelector('a.project-new-task[data-act="new-task"]') as HTMLAnchorElement;
    expect(link.textContent).toBe("New task");
    expect(link.getAttribute("href")).toBe("/?new=1&into=k3f7a2qz");
    expect(link.hidden).toBe(false);
  });
  it("offers no New task on a closed project", async () => {
    const root = await page(json(view({ state: "closed", closedAt: "2026-12-15T10:00:00Z" })));
    expect((root.querySelector("a.project-new-task") as HTMLAnchorElement).hidden).toBe(true);
  });
```

`page(answer)` resolves to the mounted root in phase 2's test file. If it resolves to something else there (the shell, or nothing), mount as its neighbours do and query the same selectors on that test's root element.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `npm --prefix web test -- newtask view projects`
Expected: FAIL, `setTaskProject` and `prefillTaskProject` are not exported from `../src/newtask`.

- [ ] **Step 3: Teach the form its project**

In `web/src/newtask.ts`:

Add the type after `HandoffStartIssue` and the fields to the three response types:

```ts
// The project a handoff files into, as the broker names it. title is GitHub's text.
interface HandoffProject {
  id: string;
  title: string;
  url: string;
  repository: string;
  issue: number;
}
```

In `HandoffCheckResponse`, after `repository?: string;`:

```ts
  project?: HandoffProject;
```

In `HandoffStartIssue`, after `labels?: string[];`:

```ts
  link?: string;
```

In `HandoffStartResponse`, after `issues?: HandoffStartIssue[];`:

```ts
  link?: string;
  project?: HandoffProject;
```

Right before the comment `// newTaskForm builds the New task planner ...`, add:

```ts
// TaskProject is the project a New task form files into: its id, and its title, which is GitHub's
// text and enters the DOM as text.
export interface TaskProject {
  id: string;
  title: string;
}

// projectHooks is each New task form's way to take or drop its project, and to say one line.
const projectHooks = new WeakMap<HTMLElement, { set: (p: TaskProject | null) => void; say: (msg: string) => void }>();

// setTaskProject names the project form files into, or with null drops it. The form has no
// project picker: the project page's New task link is the one way in.
export function setTaskProject(form: HTMLElement, p: TaskProject | null): void {
  projectHooks.get(form)?.set(p);
}

const taskProjectId = /^[a-z2-7]{8}$/;

// prefillTaskProject reads project id as the viewer may see it and names it on form. A project
// that is closed, gone or unreadable is said in one line, and the task is filed under none: the
// broker would refuse it at Plan.
export async function prefillTaskProject(form: HTMLElement, id: string, get: typeof fetch = fetch): Promise<void> {
  if (!taskProjectId.test(id)) return;
  const hooks = projectHooks.get(form);
  if (!hooks) return;
  try {
    const r = await api(`/api/projects/${encodeURIComponent(id)}`, {}, get);
    if (r.ok) {
      const v = (await r.json()) as { id?: string; title?: string; state?: string };
      if (v.id === id && v.state === "open") {
        hooks.set({ id, title: v.title ?? "" });
        return;
      }
    }
  } catch (e) {
    if (e instanceof SignInRequired) return;
  }
  hooks.say("That project is closed, or you cannot read it: this task will be filed under no project.");
}
```

In `newTaskForm`, right after the `showNotice` function:

```ts
  // The project the issues are filed under: one read-only line, with the control that drops it.
  let project: TaskProject | null = null;
  const projectLine = el("p", { className: "new-task-project", hidden: true });
  const projectName = el("span", { className: "new-task-project-name" });
  const setProject = (p: TaskProject | null) => {
    project = p;
    projectLine.hidden = !p;
    projectName.textContent = p ? p.title || p.id : "";
    if (currentId) {
      // The plan on screen was made for another project, or for none.
      currentId = "";
      currentChecked = undefined;
      preview.hidden = true;
      preview.replaceChildren();
    }
  };
  const dropProject = button("Remove", "remove-project", () => setProject(null));
  dropProject.setAttribute("aria-label", "Remove the project: file this task under no project");
  projectLine.append("Project: ", projectName, " ", dropProject);
  form.insertBefore(projectLine, controlsRow);
  projectHooks.set(root, { set: setProject, say: showNotice });
```

In `renderChecked`, right after the `if (multiSlices) { ... } else { ... }` block that pushes the drafts:

```ts
    if (checked.project) {
      kids.push(el("p", {
        className: "hint new-task-project-note",
        textContent: `${multiSlices ? "Each issue" : "The issue"} will be filed under the project ${checked.project.title || checked.project.id}.`,
      }));
    }
```

In `startHandoff`, replace `preview.replaceChildren(done);` with:

```ts
      const shown: HTMLElement[] = [done];
      if (started.project) {
        const name = started.project.title || started.project.id;
        const all = started.issues && started.issues.length > 1 ? started.issues : [{ issue: started.issue, url: started.url, link: started.link }];
        const failed = all.filter((it) => it.link !== "linked");
        const note = el("p", { className: "new-task-filed-project" });
        if (failed.length === 0) {
          note.append("Filed under the project ", safeLink(name, started.project.url), ".");
        } else {
          // The issues are filed: only their link under the umbrella issue is missing.
          note.append("Not linked under the project: ");
          failed.forEach((it, idx) => {
            if (idx > 0) note.append(", ");
            note.append(safeLink(`#${it.issue}`, it.url));
          });
          note.append(`. Add ${failed.length > 1 ? "them" : "it"} as a sub-issue of `, safeLink(name, started.project.url), " on GitHub.");
        }
        shown.push(note);
      }
      preview.replaceChildren(...shown);
```

In `form.onsubmit`, right after `if (repository.value) payload.repository = repository.value;`:

```ts
    if (project) payload.project = project.id;
```

- [ ] **Step 4: Open the form from the project page's link**

In `web/src/view.ts`, add `prefillTaskProject` to the import from `./newtask`, and right after the `addTask.onclick = () => { ... };` statement in `listRooms`:

```ts
  // The project page's New task link lands here: ?new=1 opens the form, and into=<id> names the
  // project its issues are filed under. into is not project, which filters the list.
  if (params.get("new") === "1") {
    addTask.click();
    const into = params.get("into");
    if (into) void prefillTaskProject(taskForm, into, get);
  }
```

In `web/src/projects.ts`, in `mountProject`, replace

```ts
  const tools = el("div", { className: "list-tools" });
  tools.append(notice);
```

with

```ts
  const tools = el("div", { className: "list-tools" });
  // New task files into this project: the Rooms page's form, opened with the project named.
  const newTask = el("a", { className: "project-new-task", textContent: "New task", href: `/?new=1&into=${encodeURIComponent(id)}` });
  newTask.dataset.act = "new-task";
  tools.append(notice, newTask);
```

and in `paint`, right after `if (crumb) crumb.textContent = v.title;`:

```ts
    newTask.hidden = v.state !== "open"; // a closed project takes no new work
```

In `web/src/app.css`, right after the `.new-task .notice:empty` rule:

```css
/* The project a New task files into: one read-only line, and the control that drops it. */
.new-task-project { margin: 0; display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; font-size: var(--text-small); }
.new-task-project-name { font-weight: 600; }
.new-task-filed-project { margin: 0; font-size: var(--text-small); }
/* New task on a project's page: a link drawn as the Rooms page's New task button. */
.project-new-task { border: 1px solid var(--primary); border-radius: var(--radius-control); padding: 2px 10px; background: var(--primary); color: var(--primary-foreground); text-decoration: none; }
```

- [ ] **Step 5: Build, then run the type check and the whole web suite**

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass. `web/test/vocabulary.test.ts` passes: the new strings are `New task`, `Project:`, `Remove`, the two filing sentences and the one about a project that cannot be read.

- [ ] **Step 6: Commit**

```bash
git add web/src web/test internal/humanapi/ui/dist
git commit -m "feat(web): file a new task into a project from its page"
```

### Task 13: reader pages

**Files:**
- Modify: `website/content/docs/use/repositories/projects.md` (phase 2, Task 14), `website/content/docs/use/interfaces/web-ui.md` (its `## Projects` section, phase 2, Task 15), `website/content/docs/concepts/projects.md` (phase 2, Task 14), `website/content/docs/reference/cli.md` (the `start` row's link, Task 11), `AGENTS.md` (the `internal/projectwire` row, phase 2, Task 15)

**Interfaces:**
- Consumes: the pages and anchors phase 2 wrote: `concepts/projects.md`, `use/repositories/projects.md` and its sections `## 5. Close it` and `## Project or coordination?`, `use/interfaces/web-ui.md#projects`; `reference/cli.md` and `reference/api.md` as Tasks 8 and 11 left them.
- Produces: the section `## File work into a project` (anchor `#file-work-into-a-project`) in `use/repositories/projects.md`.

Reader pages name no decision and no phase, and carry no per-row status tag.

- [ ] **Step 1: Add the how-to section**

In `website/content/docs/use/repositories/projects.md`, insert the following between the section `## 5. Close it` and the heading `## Project or coordination?`:

````markdown
## File work into a project

Steps 2 and 3 add an issue that already exists. To have Maku write the issue and put it under
the umbrella in one go, name the project when you hand the work over. A project is named by its
id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or by that issue's URL.

| From | How |
|---|---|
| A coding agent | Ask it to hand the work to Maku "in the project `acme/platform#412`". It calls `handoff` with `project`, and `start` files the issues with your `gh` |
| The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it |
| A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |

Maku checks the project before it plans anything. It must be open, you must be able to see it,
and the repository the work lands in must have the same GitHub owner as the umbrella's. To add
to a project you also need write access on GitHub to the repository of its umbrella issue;
reading that repository is enough to see the project, not to add to it. Each
issue is filed as usual, then added under the umbrella as a sub-issue; within a minute it shows on
the project's page.

One handoff plans work for one repository. A feature that spans two repositories takes one
handoff per repository, each naming the same project.

| Refusal | What it means | What to do |
|---|---|---|
| `project_unknown` | No project has that name, or you may not see it. The answer is the same for both | Check the name with `maku projects`. If the project is someone else's, ask for read access to the umbrella's repository |
| `project_closed` | The umbrella issue is closed | Reopen it on GitHub, or hand the work over without a project |
| `project_read_only` | You can see the project and cannot add to it: you lack write access to the umbrella issue's repository, which the refusal names. Being a Maku admin does not change it | Ask for write access to that repository, ask someone who has it to hand the work over, or hand it over without a project |
| `project_other_owner` | The work would land in a repository of another GitHub owner | Hand it over without a project, or name a project of that owner |
| `project_unavailable` | Maku cannot read or link projects right now, or your session cannot be passed on to the factory | Try again. From a broker in local mode, file without a project and add the sub-issue on GitHub |

### When an issue is filed but not linked

Filing and linking are two steps. If the second fails, the issue stays filed and the result
says `project_link_failed` beside it: the task runs as usual, and only its place under the
umbrella is missing. Add it by hand:

1. Open the umbrella issue on GitHub. If the issue is already listed among its sub-issues, there
   is nothing to do: GitHub refuses to add an issue that already has a parent.
2. Otherwise choose **Create sub-issue**, then **Add existing issue**, and pick the filed issue
   ([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).

Maku links an issue for you only when you could add it yourself on GitHub: you need write
access to the umbrella's repository and to the repository the issue is in.
````

In the same page, replace the front matter's `description` with:

```yaml
description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, hand each one to the factory, and follow the whole feature on one page."
```

- [ ] **Step 2: Say it on the web UI page and on the concept page**

In `website/content/docs/use/interfaces/web-ui.md`, in the `## Projects` section, add a fourth item after `3. **What is not listed:** ...`:

```markdown
4. **New task:** on an open project's page, **New task** opens the Rooms page's New task form with a `Project:` line naming the project. The issues the form files are added under the project's umbrella issue ([File work into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})). **Remove** on that line files the task under no project. The form has no project picker: start from the project's page. Everyone who sees an open project sees **New task**; adding to it also takes write access to the umbrella issue's repository, and without it **Plan** answers `project_read_only` and files nothing. If an issue is filed but could not be linked, the form says which one and links the umbrella issue to add it under.
```

In `website/content/docs/concepts/projects.md`, append this paragraph right before the page's last line, which links to the how-to (`To make one, see [Group work in a project](...)`):

```markdown
Work can also be filed straight into a project: a handoff that names one has its issues added
under the umbrella when they are filed
([File work into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})).
Naming a project changes where the issue is listed, never whether or how its task runs.
```

- [ ] **Step 3: Point the CLI reference at the new section, and the package map at the selector**

In `website/content/docs/reference/cli.md`, in the `start` row, replace the link Task 11 wrote without a fragment

```markdown
[project]({{< relref "/docs/use/repositories/projects.md" >}})
```

with

```markdown
[project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})
```

In `AGENTS.md`, in the package map's `internal/projectwire` row (phase 2, Task 15), append to the contract cell, before its closing ` |`:

```markdown
; `ParseSelector`, the three spellings of a project a caller may use, and `SameOwner`, the limit on a project's members
```

- [ ] **Step 4: Run the docs gate**

Run: `task docs`
Expected: exit 0: no dead link or anchor (`#file-work-into-a-project` exists on the how-to page), no decision id, no per-row status tag, none of the four refused terms.

- [ ] **Step 5: Run the whole gate and open PR 4**

Run: `task check`
Expected: exit 0.

```bash
git add website/content/docs AGENTS.md
git commit -m "docs(website): explain filing work into a project"
git push -u origin feat/projects-web-newtask
gh pr create --title "feat(web): file a new task into a project" --body "$(cat <<'EOF'
## What

Phase 3 of Projects, slice 4 of 4.

- An open project's page offers **New task**: it opens the Rooms page's form at
  `/?new=1&into=<id>` with a read-only `Project:` line and a Remove control. The form has no
  project picker.
- The form sends `project` to `/api/handoffs`, says the issues will be filed under the project,
  and after filing names any issue that was filed but not linked, with the umbrella issue to add
  it under.
- Reader pages: "File work into a project" in the how-to (from a coding agent, the web UI and the
  terminal; one handoff per repository; the refusals; linking by hand), and the web UI page.

## Testing

`task check`
EOF
)"
```

---

## Self-review

**Spec coverage.**

| Spec, "Handoff, CLI and MCP (phase 3)" and decisions 6, 13 | Task |
|---|---|
| `handoff({project})` takes an id, `owner/name#N` or the umbrella's URL | 1, 6 |
| The broker resolves it to an open project the caller may see, before anything is filed; adding to it also asks write on the umbrella's repository (deviation 13, `project_read_only`) | 3, 6 |
| Same owner as the plan's repository, one function to lift the limit | 1 (`SameOwner`), 3, 6 |
| The issue is filed as today, then linked with `AddSubIssue` through the umbrella repository's forge | 2, 3, 7, 8, 9, 11 |
| A failed link leaves the issue filed and reports `project_link_failed` | 7, 8, 9, 11, 12 |
| `handoff_check` validates the project, and files nothing | 6 |
| A sponsored principal names no project | 6 |
| Web: New task on the project page, prefilled, no picker | 12 |
| `maku projects`, `maku rooms --project`, `maku needs --project`, the Project line of `maku status` | 10, 11 |
| `rooms_list` and `inbox` take `project`; no new listed tool | 5 (and 8 for the unlisted `handoff_link`) |
| Reader pages | 8 (API reference), 11 (CLI reference), 13 |

**Placeholder scan.** No step says "similar to", "as above" or "add error handling". Two steps edit single-line Markdown table rows by exact substring and say what to do when the substring moved, as phase 2's reference task does: the rows are too long to reproduce.

**Type consistency.** `projectwire.Selector`, `ParseSelector`, `Matches`, `SameOwner` (Task 1) are used with those names in Tasks 3, 5, 6 and 11. `forge.IssueID` (Task 2) is `api.SubIssueForge.IssueID` (Task 3). `runrequest.ProjectMember` and `LinkProjectMember` (Task 4) are `humanapi.ProjectLinker` (Task 6) and `fakeProjectLinker` (Task 6). `handoffProject` (Task 6) has the JSON of `maku.HandoffProject` (Task 9) and of the web's `HandoffProject` (Task 12): `id`, `title`, `url`, `repository`, `issue`. The link words are `linked` and `project_link_failed` in `projectLinked`/`projectLinkFailed` (Task 7), `maku.ProjectLinked`/`maku.ProjectLinkFailed` (Task 9) and the web's string comparisons (Task 12). `handoffLinks` (Task 8) has the JSON of `maku.HandoffLinks` (Task 9). `Server.ProjectForges` is the factory's (Task 3); `Server.ProjectLinks` is the broker's (Task 6). `project_read_only` is one code on both sides: the factory's `{"error":"project_read_only"}` 403 (Task 3), the broker's `errProjectReadOnly(repository)` and its 403 in `handoffProjectStatus` (Task 6), the reference row (Task 8), the web test's refusal (Task 12) and the how-to's row (Task 13). `writesRepository` (Task 6) is the only new access helper; `handoff_check`, the web start and `handoff_link` reach it through `handoffProjectFor`.

**What the executor must check against the merged phases.** Phase 2's code is cited from its plan, not from disk: before Task 5, open `internal/humanapi/projects.go` and confirm `projectScope`'s loop still reads `all[i].Name != project`, and that `projectFor`, `projects`, `fakeProjects`, `testProject`, `ssoEnv` and `projectsOn` have the signatures the Interfaces blocks name. Before Task 12, confirm `mountProject` still builds `tools` and `paint` as quoted, and what `page(...)` resolves to in `web/test/projects.test.ts`.




