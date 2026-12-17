# Projects, phase 2: the Projects view: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A signed-in person opens `/projects`, sees the maku projects they may read, opens one, and reads its members by repository with each room's status, its pull requests and its cost; a room row and a room page name their project.

**Architecture:** The factory (phase 1) mirrors each labelled umbrella issue into a `Project` object. The broker reads those objects live through `internal/projectview.Source`, filters each one per viewer with the pure `projectview.Filter` (the umbrella's repository gates the project, each member gates on its own), and serves the result as `internal/projectwire` JSON on `GET /api/projects` and `GET /api/projects/{id}`. Live status and needs-you per member come from the one room-row builder, `roomRows`. The web UI adds `web/src/projects.ts` on the shared shell of phase 0, a fifth header link behind the `projects` capability, and chips on the room list and the room page.

**Tech Stack:** Go (stdlib `testing`, controller-runtime's fake client, `httptest`), vanilla TypeScript with vitest and jsdom, Helm, Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-16-projects-design.md`](../specs/2026-12-16-projects-design.md), phase 2 only. Phase 0 (the Rooms refactor and the shell), phase 1 (the `Project` kind and its poller) and phase 3 (handoff, CLI, MCP filters) have their own plans. This plan starts once phases 0 and 1 are merged.

## Global Constraints

- **TDD.** The failing test first, then the least code that passes it. Every task ends in a commit.
- **Go tests:** `go test -race -count=1`, stdlib `testing` only, table-driven, hand-written fakes. No testify, no gomock.
- **`task check` exits 0 before each pull request.** It needs a running Docker daemon. Run it once per slice, never two suites at once on this laptop.
- **Lint through `task lint`**, never a bare `golangci-lint run`.
- **SPDX first line** on every new `.go` file (`// SPDX-License-Identifier: Apache-2.0`, enforced by `hack/spdx.sh`) and on every new `web/src/*.ts` file (the convention of 70 of 71 files there).
- **Nothing unredacted leaves the request.** Logs carry ids, repositories and closed codes. Never a title, a payload or an upstream error text that could echo one.
- **The unfiltered `Project` never leaves the broker.** Every route goes through `projectview.Filter` or `projectview.RefFor`.
- **`internal/projectwire` imports the standard library only.** Its own test enforces it (`hack/slackdeps.sh` covers only what `maku-slack` links).
- **Web:** no framework, no `innerHTML`, tokens from `web/src/app.css` only, the five font sizes of `web/DESIGN.md`. Titles from GitHub are untrusted and set with `textContent`.
- **Reader pages** pass `task docs`: no design decision ids, no per-row status tags, no dead links, none of the refused words.
- **One branch and one pull request per slice.** Conventional Commits. Pull request titles and bodies in English.
- **No `Co-Authored-By` trailer and no "Generated with" line**, in commits or pull requests.
- **Never run a command with `HOME=...` or `env -i`.**
- **Ignore every `.worktrees/` directory.**

## Verified before planning (read at `2f82a2a1`)

| Question | Answer |
|---|---|
| How does the broker decide a viewer reads a repository? | `(*Server).gate`, `internal/humanapi/access.go:44-73`: a sponsored principal by room membership only, an admin always, anyone else through `Identity.Login` then `Access.CanRead`. A missing login is `unlinked`, an error is `denied` with the error. |
| Can `gate` be asked about a repository with no Room? | Yes. `createRoom` already builds `&v1alpha1.Room{Spec: v1alpha1.RoomSpec{Repository: ...}}` for `admits` (`internal/humanapi/rooms.go:98-102`). A synthetic Room has no members, so a sponsored principal is denied. |
| How does the room list check repositories? | `roomRows`, `internal/humanapi/rooms.go:561-709`: one probe per distinct repository, `errgroup` capped at `roomRepoCheckLimit = 8` (`:531`), under `accessWait` (10 s). Filters run after the gate (`:650`). |
| What does `repo=` do for a repository the viewer cannot read? | Nothing special: the room fails the gate first, so the list is `200` and short. `project=` matches it: an unknown or invisible project lists nothing. |
| Where is a row's status computed? | `stampStatus`, `internal/humanapi/rooms.go:744-763`, from `summary.StatusLine`. `rowStatus{Kind, Icon, Text}` at `:254-258`. |
| Who else calls `roomRows`? | `chathome.go:112`, `inbox.go:106`, `mcpread.go:63`. All pass a `&roomFilter{...}` literal, so new fields default to zero. |
| Who calls `closedRows`, `closedCount`, `eachClosed`? | Only `listRooms` (`rooms.go:498`, `:509`) and `closedlist.go` itself. |
| Does a test pin `roomRow`'s fields? | Yes. `TestViewRowCarriesEveryField` requires each field in `roomview.Row` or in `roomRowOnlyFields` (`internal/humanapi/mcprow_test.go:14`). |
| Does `rooms_list`'s MCP output schema refuse extra row fields? | No (`internal/humanapi/mcp.go:122`): a row has no `additionalProperties: false`. |
| Where are routes and UI paths registered? | `internal/humanapi/server.go:375-379` (UI), `:382` (`GET /api/rooms`), `:397` (coordination routes only while `CoordinationViews != nil`). |
| Where are capabilities filled? | `internal/humanapi/install.go:44-52` (type) and `:154-160` (values). |
| How does a live view source look? | `internal/coordinationview/live.go:22-25`: `Source{Reader client.Reader; Namespace string}`, `apierrors.IsNotFound` to a not-found sentinel, anything else to an unavailable one. The broker passes `mgr.GetAPIReader()` (`internal/app/broker.go:419`). |
| In which namespace does the broker read factory objects? | Its own: the Role's `tasks` rule is in the release namespace (`charts/maku/templates/broker-rbac.yaml:24-28`), and `coordinationViews(cfg, mgr.GetAPIReader(), ns)` uses the broker's `ns`. |
| Is `summary/v1` Kubernetes-free? | Yes. `internal/summary` imports the standard library, `internal/envelope` and `internal/policy/matrix`. `Status.Repository` is at `internal/summary/summary.go:247-248`, filled by `summaryOf` at `internal/humanapi/summary.go:65-67`. |
| How is a broker config switch declared? | `HumanConfig.Needs NeedsConfig` with `json:"needs,omitzero"` (`internal/config/config.go:115`). Mode `local` refuses a closed list of blocks (`:1461-1511`); a new block is accepted. |
| What is a valid id? | `envelope.ValidID(s)`, `^[a-z2-7]{8}$` (`internal/envelope/envelope.go:22-25`). |
| Which test server builder do humanapi tests use? | `setup(t, opts ...option) env` (`internal/humanapi/ws_test.go:310-355`), with `header(user)`, `admin(user)`, `get(t, e, path, h)`, `world(reads).option()`, `abc(t)` (rooms A on `Smana/a`, B on `Smana/b`, C with no repository), `rowsFor`, `needsOn`, `needsWorld`, `needsOf`, `closedLog`. |
| Is there a shared money helper in the web UI? | No. `usd` is a local closure in `spendWords` (`web/src/summary.ts:282`); four other files carry their own. |
| How does a non-task link stay clickable in a stretched row? | `.rooms .room-row a:not(.task-link), .rooms .room-row button { position: relative; z-index: 1; }` (`web/src/app.css:968`), above `.rooms .task-link::after` (`:965`). |
| Which CSS enumerates the header links? | `web/src/app.css:1492`, `:1507-1508`, `:1509`, `:1512`: four selector lists naming `.rooms-link, .routines-link, .policies-link, .learning-link`. |
| Which tests pin four header links? | `web/test/settings-link.test.ts:67-93` (order, hrefs, `links[2]` is the shield) and the `header nav colours` test (`:187-199`). |
| How does a shared chart value reach both halves? | `global.slack` in `charts/agent-factory/values.yaml:16-30`, read with `dig ... (.Values.global \| default dict)` in `charts/maku/templates/_helpers.tpl:359`. The umbrella's schema is closed at the root. |
| Does mode `local` render `broker.human` verbatim? | No. `charts/maku/templates/broker-config.yaml` renders `mode: local` and `skillRecommendations` alone; mode `oidc` renders `ap.human` (`_helpers.tpl:495-541`). |
| What does `task docs` refuse? | `hack/docs.sh`: design ids outside backticks, status words such as "in review" and "(phase N", dead relative links. `AGENTS.md` is in scope; `CLAUDE.md` is a symlink to it. |

## Spec deviations (whole plan)

1. **A five-second memo of the Project list.** The spec says the `Source` reads with an uncached reader, and it does. `internal/humanapi` keeps the last list for `projectsTTL` (5 s) per replica, because the room list refreshes every 10 s per viewer and now stamps a chip per row. Visibility is still decided per request; `GET /api/projects/{id}` is never memoised.
2. **Two more wire types.** `projectwire.Status` and `projectwire.PullRequest` are the shapes of `status` and `pullRequests[]` in the spec's JSON.
3. **A member needs you when any of its task rooms does.** `status` is the newest task's room; `needsYou` is true when any room of the member's tasks waits on the viewer, since an older task can still hold a merge.
4. **`project=` with an unknown or invisible project is `200` with an empty list**, as `repo=` with an unreadable repository is today. No `404` could tell a project exists.
5. **The two pages are registered only while the feature is on**, like the API routes. Off, `/projects` is the mux's `404`.
6. **Sponsored principals see no project and no chip.** The spec is silent; this fails closed.
7. **`usd` becomes an export of `web/src/summary.ts`**, since no shared helper existed, and a `folder` icon joins `web/src/icons.ts`.
8. **The shared chart value is `global.projects.label`** on the umbrella chart (`charts/agent-factory`), declared by phase 1's Task 3; this plan's Task 7 adds only the broker's reading of it. The `maku` chart turns `human.projects.enabled` on from it, and `maku-factory` takes it as `config.projects.label` when its own is unset. Task 7 first checks what phase 1 already threads.
9. **The index order** (the spec gives none): open before closed, then most needs-you, then title.
10. **The package-map rows for `internal/projectwire` and `internal/projectview` ship with the packages** (Task 3), since `AGENTS.md` says every listed package exists.
11. **No broker metric and no span** for the project routes: the spec asks for none.
12. **Stale means three poll periods (180 s), not two.** Phase 1 writes an unchanged project's `observedAt` every second pass, so a two-period threshold would flicker on a healthy project.

## File Structure

| File | Status | Responsibility |
|---|---|---|
| `internal/projectwire/wire.go`, `wire_test.go` | create | `project/v1`, the index row, the room's `Ref`; stdlib only |
| `internal/projectview/source.go`, `source_test.go` | create | `Source` over an uncached reader, the two sentinels |
| `internal/projectview/filter.go`, `filter_test.go` | create | `Viewer`, `Live`, `Filter`, `RowOf`, `RefFor` |
| `internal/humanapi/projects.go`, `projects_test.go` | create | the `Projects` interface, the list memo, the viewer, the two routes, `projectScope` |
| `internal/humanapi/server.go`, `install.go` | modify | the `Projects` field, routes, the capability |
| `internal/humanapi/rooms.go`, `closedlist.go`, `needs.go`, `summary.go`, `mcprow_test.go` | modify | `roomRow.Project`, `project=`, `status.project` |
| `internal/summary/summary.go` | modify | `Status.Project` |
| `internal/config/config.go`, `config_test.go` | modify | `human.projects.enabled` |
| `internal/app/broker.go`, `broker_test.go` | modify | `projectViews` wiring |
| `charts/maku/templates/broker-rbac.yaml`, `broker-config.yaml`, `_helpers.tpl`, `values.schema.json`, `tests/render.sh` | modify | RBAC, the rendered key |
| `charts/agent-factory/values.yaml`, `values.schema.json`, `tests/render.sh`, `tests/golden/*` | modify | `global.projects.label` |
| `charts/maku-factory/templates/configmap.yaml` | modify | the label from the global value |
| `web/src/projects.ts`, `web/test/projects.test.ts` | create | the index and the project page |
| `web/src/settingslink.ts`, `install-banner.ts`, `icons.ts`, `main.ts`, `summary.ts`, `strip.ts`, `rooms-table.ts`, `view.ts`, `app.css` | modify | nav, routes, chips, filter, styles |
| `web/DESIGN.md` | modify | five header links |
| `internal/humanapi/ui/dist/` | rebuild | the committed bundle |
| `website/content/docs/concepts/projects.md`, `use/repositories/projects.md` | create | reader pages |
| `website/content/docs/reference/api.md`, `reference/config.md`, `use/interfaces/web-ui.md`, `concepts/glossary.md`, `concepts/_index.md`, `use/repositories/_index.md`, `status.md`, `AGENTS.md` | modify | reference and map |

## Slices

| Pull request | Branch | Tasks |
|---|---|---|
| 1. Broker read model | `feat/projects-read-model` | 1 to 7 |
| 2. Rooms integration | `feat/projects-rooms` | 8, 9 |
| 3. Web | `feat/projects-web` | 10 to 13 |
| 4. Reader pages | `docs/projects-reader-pages` | 14, 15 |

Each slice branches from `main` after the previous one merged. Before Task 1, confirm the contracts this plan consumes:

```bash
cd /home/smana/Sources/maku
grep -n "type Project struct\|type ProjectMember struct\|ProjectClosed\|ProjectOpen" api/factory/v1alpha1/project_types.go
grep -n "export function mountShell\|export interface Crumb" web/src/shell.ts
grep -n "export function statusCell\|export function roomRow\|export interface RoomRow" web/src/rooms-table.ts
```

Expected: every pattern matches. If one does not, stop: phase 0 or phase 1 is not merged.

---

# Pull request 1: broker read model

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-read-model
```

### Task 1: `internal/projectwire`

**Files:**
- Create: `internal/projectwire/wire.go`
- Test: `internal/projectwire/wire_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces: `projectwire.Schema`, `View`, `Group`, `Member`, `Status`, `PullRequest`, `Row`, `Progress`, `Ref`.

- [ ] **Step 1: Write the failing test**

Create `internal/projectwire/wire_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"time"
)

// The spec's project/v1 example, key for key and in its order.
const specExample = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","observedAt":"2026-12-16T10:02:11Z","progress":{"done":4,"total":6},"needsYou":1,"costMicroUSD":8420000,"restricted":0,"unserved":1,"truncated":0,"groups":[{"repository":"acme/platform","members":[{"issue":413,"title":"OIDC client","url":"https://github.com/acme/platform/issues/413","state":"open","room":"h2k9x4mb","status":{"kind":"reviewing","icon":"review","text":"Reviewing"},"needsYou":false,"pullRequests":[{"repository":"acme/platform","number":420,"state":"open","url":"https://github.com/acme/platform/pull/420"}],"costMicroUSD":2310000}]}]}`

func example() View {
	at := time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC)
	cost := int64(8420000)
	return View{Schema: Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", ObservedAt: &at, Progress: Progress{Done: 4, Total: 6},
		NeedsYou: 1, CostMicroUSD: &cost, Unserved: 1,
		Groups: []Group{{Repository: "acme/platform", Members: []Member{{Issue: 413, Title: "OIDC client",
			URL: "https://github.com/acme/platform/issues/413", State: "open", Room: "h2k9x4mb",
			Status:       &Status{Kind: "reviewing", Icon: "review", Text: "Reviewing"},
			PullRequests: []PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}},
			CostMicroUSD: 2310000}}}}}
}

func TestViewReadsAsTheSpecsJSON(t *testing.T) {
	got, err := json.Marshal(example())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != specExample {
		t.Fatalf("got\n%s\nwant\n%s", got, specExample)
	}
}

func TestCostIsOmittedOnlyWhenWithheld(t *testing.T) {
	zero := int64(0)
	for name, tc := range map[string]struct {
		cost *int64
		want bool
	}{
		"withheld":       {nil, false},
		"a known zero":   {&zero, true},
		"a known amount": {example().CostMicroUSD, true},
	} {
		t.Run(name, func(t *testing.T) {
			v := example()
			v.CostMicroUSD = tc.cost
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil {
				t.Fatal(err)
			}
			if _, has := keys["costMicroUSD"]; has != tc.want {
				t.Fatalf("costMicroUSD present = %v, want %v", has, tc.want)
			}
		})
	}
}

func TestRowAndRefKeys(t *testing.T) {
	row, err := json.Marshal(Row{ID: "k3f7a2qz", Title: "SSO", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", Repositories: 2, Progress: Progress{Done: 1, Total: 3}, NeedsYou: 1, Open: 2})
	if err != nil {
		t.Fatal(err)
	}
	const wantRow = `{"id":"k3f7a2qz","title":"SSO","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","repositories":2,"progress":{"done":1,"total":3},"needsYou":1,"open":2}`
	if string(row) != wantRow {
		t.Fatalf("row\n%s\nwant\n%s", row, wantRow)
	}
	ref, err := json.Marshal(Ref{ID: "k3f7a2qz", Title: "SSO"})
	if err != nil {
		t.Fatal(err)
	}
	if string(ref) != `{"id":"k3f7a2qz","title":"SSO"}` {
		t.Fatalf("ref %s", ref)
	}
}

// The CLI and the MCP relay import this package: it links the standard library and nothing else.
func TestImportsTheStandardLibraryOnly(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") {
				t.Errorf("%s imports %s: projectwire is standard library only", e.Name(), path)
			}
		}
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 ./internal/projectwire/`
Expected: FAIL to build, `undefined: View`.

- [ ] **Step 3: Write the package**

Create `internal/projectwire/wire.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package projectwire is a maku project as its JSON reads once the broker has filtered it for one
// viewer: project/v1 (View), a row of the index (Row) and the reference a room row and summary/v1
// carry (Ref). It imports the standard library only, so the web UI's contract, the CLI and the MCP
// relay share one shape without linking the Project CRD's types. The unfiltered object is
// api/factory/v1alpha1's; internal/projectview turns one into the other.
package projectwire

import "time"

// Schema is View's schema field.
const Schema = "project/v1"

// View is GET /api/projects/{id}: one project as one viewer may read it. Progress, NeedsYou and
// the groups cover the members the viewer sees; Restricted counts those they do not.
type View struct {
	Schema     string     `json:"schema"`
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	URL        string     `json:"url"`
	Repository string     `json:"repository"`
	Issue      int        `json:"issue"`
	State      string     `json:"state"` // open or closed
	ClosedAt   *time.Time `json:"closedAt,omitempty"`
	// ObservedAt is the factory's last successful sync: the page says when it is old.
	ObservedAt *time.Time `json:"observedAt,omitempty"`
	Progress   Progress   `json:"progress"`
	NeedsYou   int        `json:"needsYou"`
	// CostMicroUSD is the visible members' cost. Nil, and so absent, while Restricted is above
	// zero: a total that leaves members out would read as the feature's cost.
	CostMicroUSD *int64 `json:"costMicroUSD,omitempty"`
	Restricted   int    `json:"restricted"`
	Unserved     int    `json:"unserved"`
	Truncated    int    `json:"truncated"`
	Groups       []Group `json:"groups"`
}

// Group is the visible members of one repository.
type Group struct {
	Repository string   `json:"repository"`
	Members    []Member `json:"members"`
}

// Member is one issue below the umbrella. Room is its newest task's room, absent without a task;
// Status is that room's status line, absent once the room is gone. Project is the id of a nested
// project when the member is itself an umbrella.
type Member struct {
	Issue        int           `json:"issue"`
	Title        string        `json:"title"`
	URL          string        `json:"url"`
	State        string        `json:"state"` // open or closed
	Room         string        `json:"room,omitempty"`
	Status       *Status       `json:"status,omitempty"`
	NeedsYou     bool          `json:"needsYou"`
	PullRequests []PullRequest `json:"pullRequests,omitempty"`
	CostMicroUSD int64         `json:"costMicroUSD"`
	Project      string        `json:"project,omitempty"`
}

// Status is a room's status line as the room list gives it: fixed words, never agent text.
type Status struct {
	Kind string `json:"kind"`
	Icon string `json:"icon"`
	Text string `json:"text"`
}

// PullRequest is a pull request that carries a member. State is open, closed or merged.
type PullRequest struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	State      string `json:"state"`
	URL        string `json:"url"`
}

// Row is one project of GET /api/projects. Repositories is how many the visible members span;
// Open is how many of them are open.
type Row struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	URL          string   `json:"url"`
	Repository   string   `json:"repository"`
	Issue        int      `json:"issue"`
	State        string   `json:"state"`
	Repositories int      `json:"repositories"`
	Progress     Progress `json:"progress"`
	NeedsYou     int      `json:"needsYou"`
	Open         int      `json:"open"`
}

// Progress is the closed members over all the visible ones.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Ref names a room's project: roomRow.project and summary/v1's status.project.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `gofmt -l internal/projectwire/ && go test -race -count=1 ./internal/projectwire/`
Expected: no file listed, then `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/projectwire
git commit -m "feat(projectwire): add the project/v1 wire types"
```

### Task 2: `projectview.Source`

**Files:**
- Create: `internal/projectview/source.go`
- Test: `internal/projectview/source_test.go`

**Interfaces:**
- Consumes: `v1alpha1.Project`, `v1alpha1.ProjectList` (phase 1), `client.Reader`.
- Produces: `projectview.Source{Reader, Namespace}` with `List(ctx) ([]v1alpha1.Project, error)` and `Get(ctx, id) (v1alpha1.Project, error)`; `projectview.ErrNoProject`; `projectview.ErrProjectsUnavailable`.

- [ ] **Step 1: Confirm the scheme registers the kind**

Run: `grep -n "Project{}" api/factory/v1alpha1/*.go`
Expected: a registration line naming `&Project{}` and `&ProjectList{}`. The broker's scheme calls `factoryv1alpha1.AddToScheme` (`internal/app/broker.go`), so no scheme change is needed.

- [ ] **Step 2: Write the failing test**

Create `internal/projectview/source_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"context"
	"errors"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const ns = "agent-system"

func stored(name, namespace string) *v1alpha1.Project {
	return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412}}
}

func reader(t *testing.T, objs ...client.Object) client.Reader {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

// failing is an API server that cannot answer.
type failing struct{ client.Reader }

func (failing) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("apiserver down")
}

func (failing) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return errors.New("apiserver down")
}

func TestSourceListsItsNamespaceOnly(t *testing.T) {
	r := reader(t, stored("k3f7a2qz", ns), stored("m4g7b3ra", ns), stored("zzzzzzzz", "elsewhere"))
	got, err := Source{Reader: r, Namespace: ns}.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range got {
		names = append(names, p.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"k3f7a2qz", "m4g7b3ra"}) {
		t.Fatalf("listed %v", names)
	}
}

func TestSourceGet(t *testing.T) {
	r := reader(t, stored("k3f7a2qz", ns), stored("zzzzzzzz", "elsewhere"))
	for _, tc := range []struct {
		name string
		src  Source
		id   string
		want error
	}{
		{"a project of the namespace", Source{Reader: r, Namespace: ns}, "k3f7a2qz", nil},
		{"a missing project", Source{Reader: r, Namespace: ns}, "aaaaaaaa", ErrNoProject},
		{"another namespace's project", Source{Reader: r, Namespace: ns}, "zzzzzzzz", ErrNoProject},
		{"an API server that cannot answer", Source{Reader: failing{r}, Namespace: ns}, "k3f7a2qz", ErrProjectsUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.src.Get(t.Context(), tc.id)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v, want %v", err, tc.want)
			}
			if tc.want == nil && (got.Name != tc.id || got.Spec.Issue != 412) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSourceListFailureIsUnavailable(t *testing.T) {
	_, err := Source{Reader: failing{reader(t)}, Namespace: ns}.List(t.Context())
	if !errors.Is(err, ErrProjectsUnavailable) {
		t.Fatalf("err %v", err)
	}
}
```

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test -race -count=1 ./internal/projectview/`
Expected: FAIL to build, `undefined: Source`.

- [ ] **Step 4: Write the source**

Create `internal/projectview/source.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package projectview is the broker's read model of a maku project: Source reads the factory's
// Project objects live, and Filter turns one into the projectwire view one viewer may read. The
// umbrella's repository gates the project and each member gates on its own repository; the
// unfiltered object never leaves the broker. Filter, RowOf and RefFor are pure.
package projectview

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// The two ways a read fails: there is no such project, or the objects could not be read. A
// consumer answers the first 404 and the second 503. Neither wraps the API server's error, whose
// text is not the caller's to see.
var (
	ErrNoProject           = errors.New("no such project")
	ErrProjectsUnavailable = errors.New("projects unavailable")
)

// Source reads Project objects in Namespace, the one the factory writes them in. Reader must be
// uncached (the manager's API reader): a stale informer must never decide what a viewer sees. It
// only gets and lists.
type Source struct {
	Reader    client.Reader
	Namespace string
}

// List is every Project of the namespace, open and closed, unfiltered. A read failure is
// ErrProjectsUnavailable.
func (s Source) List(ctx context.Context) ([]v1alpha1.Project, error) {
	var list v1alpha1.ProjectList
	if err := s.Reader.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
		return nil, fmt.Errorf("list projects: %w", ErrProjectsUnavailable)
	}
	return list.Items, nil
}

// Get is the Project named id, unfiltered. A missing one is ErrNoProject; any other failure is
// ErrProjectsUnavailable.
func (s Source) Get(ctx context.Context, id string) (v1alpha1.Project, error) {
	var p v1alpha1.Project
	err := s.Reader.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &p)
	switch {
	case apierrors.IsNotFound(err):
		return v1alpha1.Project{}, fmt.Errorf("project %s: %w", id, ErrNoProject)
	case err != nil:
		return v1alpha1.Project{}, fmt.Errorf("read project: %w", ErrProjectsUnavailable)
	}
	return p, nil
}
```

- [ ] **Step 5: Run the test to verify it passes**

Run: `go test -race -count=1 ./internal/projectview/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/projectview
git commit -m "feat(projectview): read Project objects through an uncached source"
```

### Task 3: `projectview.Filter`, `RowOf`, `RefFor`

**Files:**
- Create: `internal/projectview/filter.go`
- Test: `internal/projectview/filter_test.go`
- Modify: `AGENTS.md` (package map)

**Interfaces:**
- Consumes: `v1alpha1.Project` (phase 1), `projectwire` (Task 1).
- Produces: `projectview.Viewer{Admin bool; CanRead func(repository string) bool}`; `projectview.Live{Status *projectwire.Status; NeedsYou bool}`; `Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.View, bool)`; `RowOf(view projectwire.View) projectwire.Row`; `RefFor(projects []v1alpha1.Project, v Viewer) map[string]projectwire.Ref`.

- [ ] **Step 1: Write the failing test**

Create `internal/projectview/filter_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

func mem(repo string, issue int32, state string, tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember {
	n := strconv.Itoa(int(issue))
	return v1alpha1.ProjectMember{Repository: repo, Issue: issue, Title: "issue " + n,
		URL: "https://github.com/" + repo + "/issues/" + n, State: state, Tasks: tasks}
}

func task(name string, cost int64) v1alpha1.ProjectTask {
	return v1alpha1.ProjectTask{Name: name, CostMicroUSD: cost}
}

// feature is an umbrella on acme/platform with members in three repositories, written in the
// order GitHub listed them.
func feature() v1alpha1.Project {
	at := metav1.NewTime(time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC))
	oidc := mem("acme/platform", 413, "open", task("h2k9x4mb", 2_310_000), task("a2k9x4ma", 100_000))
	oidc.PullRequests = []v1alpha1.ProjectPullRequest{{Repository: "acme/platform", Number: 420, State: "open",
		URL: "https://github.com/acme/platform/pull/420"}}
	return v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "k3f7a2qz", Namespace: ns},
		Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412},
		Status: v1alpha1.ProjectStatus{Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
			State: v1alpha1.ProjectOpen, ObservedAt: &at, Unserved: 1, Truncated: 2,
			Members: []v1alpha1.ProjectMember{
				mem("acme/web", 9, "closed", task("w2k9x4mc", 1_000_000)),
				oidc,
				mem("acme/infra", 3, "open"),
			}}}
}

func readsOnly(repos ...string) Viewer {
	return Viewer{CanRead: func(r string) bool { return slices.Contains(repos, r) }}
}

// shape is what the filter rule decides, as one comparable value. Cost is -1 when withheld.
type shape struct {
	Groups                            []string
	Done, Total, NeedsYou, Restricted int
	Cost                              int64
}

func shapeOf(v projectwire.View) shape {
	s := shape{Done: v.Progress.Done, Total: v.Progress.Total, NeedsYou: v.NeedsYou, Restricted: v.Restricted, Cost: -1}
	if v.CostMicroUSD != nil {
		s.Cost = *v.CostMicroUSD
	}
	for _, g := range v.Groups {
		line := g.Repository + ":"
		for _, m := range g.Members {
			line += " #" + strconv.Itoa(m.Issue)
		}
		s.Groups = append(s.Groups, line)
	}
	return s
}

func TestFilterAppliesTheViewersReads(t *testing.T) {
	waiting := map[string]Live{"h2k9x4mb": {NeedsYou: true}}
	for _, tc := range []struct {
		name   string
		viewer Viewer
		live   map[string]Live
		ok     bool
		want   shape
	}{
		{name: "an admin sees every member and the cost", viewer: Viewer{Admin: true}, ok: true,
			want: shape{Groups: []string{"acme/platform: #413", "acme/infra: #3", "acme/web: #9"}, Done: 1, Total: 3, Cost: 3_410_000}},
		{name: "an unreadable member is counted, and the cost withheld", viewer: readsOnly("acme/platform", "acme/web"), ok: true,
			want: shape{Groups: []string{"acme/platform: #413", "acme/web: #9"}, Done: 1, Total: 2, Restricted: 1, Cost: -1}},
		{name: "progress and needs-you cover the visible members only", viewer: readsOnly("acme/platform"), live: waiting, ok: true,
			want: shape{Groups: []string{"acme/platform: #413"}, Total: 1, NeedsYou: 1, Restricted: 2, Cost: -1}},
		{name: "no read on the umbrella's repository: no project", viewer: readsOnly("acme/web", "acme/infra")},
		{name: "a viewer with no check reads nothing", viewer: Viewer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, ok := Filter(feature(), tc.viewer, tc.live)
			if ok != tc.ok {
				t.Fatalf("visible = %v, want %v", ok, tc.ok)
			}
			if !ok {
				if !reflect.DeepEqual(view, projectwire.View{}) {
					t.Fatalf("an invisible project leaked %+v", view)
				}
				return
			}
			if got := shapeOf(view); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestFilterCopiesTheUmbrellaAndItsMembers(t *testing.T) {
	p := feature()
	p.Status.Members[2].Project = "n5h7c4sb" // acme/infra#3 is itself an umbrella
	status := &projectwire.Status{Kind: "running", Icon: "●", Text: "Implementing"}
	view, ok := Filter(p, Viewer{Admin: true}, map[string]Live{
		"h2k9x4mb": {Status: status},
		"a2k9x4ma": {NeedsYou: true, Status: &projectwire.Status{Kind: "waiting-you", Icon: "◷", Text: "Waiting for you"}},
	})
	if !ok {
		t.Fatal("an admin must see the project")
	}
	at := time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC)
	if view.Schema != projectwire.Schema || view.ID != "k3f7a2qz" || view.Title != "SSO for tenants" ||
		view.URL != "https://github.com/acme/platform/issues/412" || view.Repository != "acme/platform" || view.Issue != 412 ||
		view.State != "open" || view.ClosedAt != nil || view.ObservedAt == nil || !view.ObservedAt.Equal(at) ||
		view.Unserved != 1 || view.Truncated != 2 {
		t.Fatalf("umbrella: %+v", view)
	}
	oidc := view.Groups[0].Members[0]
	want := projectwire.Member{Issue: 413, Title: "issue 413", URL: "https://github.com/acme/platform/issues/413", State: "open",
		Room: "h2k9x4mb", Status: status, NeedsYou: true, CostMicroUSD: 2_410_000,
		PullRequests: []projectwire.PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}}}
	if !reflect.DeepEqual(oidc, want) {
		t.Fatalf("member\n got %+v\nwant %+v", oidc, want)
	}
	infra := view.Groups[1].Members[0]
	if infra.Room != "" || infra.Status != nil || infra.NeedsYou || infra.Project != "n5h7c4sb" {
		t.Fatalf("a member without a task: %+v", infra)
	}
}

func TestFilterDefaultsBeforeTheFirstSync(t *testing.T) {
	p := v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "k3f7a2qz"}, Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412}}
	view, ok := Filter(p, Viewer{Admin: true}, nil)
	if !ok || view.Title != "acme/platform#412" || view.State != "open" || view.ObservedAt != nil ||
		view.Groups == nil || len(view.Groups) != 0 || view.CostMicroUSD == nil || *view.CostMicroUSD != 0 {
		t.Fatalf("%+v", view)
	}
}

func TestRowOf(t *testing.T) {
	view, _ := Filter(feature(), readsOnly("acme/platform", "acme/web"), map[string]Live{"h2k9x4mb": {NeedsYou: true}})
	got := RowOf(view)
	want := projectwire.Row{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", Repositories: 2,
		Progress: projectwire.Progress{Done: 1, Total: 2}, NeedsYou: 1, Open: 1}
	if got != want {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestRefFor(t *testing.T) {
	open := feature()
	closed := feature()
	closed.Name, closed.Status.State, closed.Status.Title = "a2aaaaaa", v1alpha1.ProjectClosed, "An older feature"
	sso := projectwire.Ref{ID: "k3f7a2qz", Title: "SSO for tenants"}
	for _, tc := range []struct {
		name   string
		viewer Viewer
		want   map[string]projectwire.Ref
	}{
		{"an admin: every task of every member, the open project first", Viewer{Admin: true},
			map[string]projectwire.Ref{"h2k9x4mb": sso, "a2k9x4ma": sso, "w2k9x4mc": sso}},
		{"a member's rooms only where its repository is readable", readsOnly("acme/platform"),
			map[string]projectwire.Ref{"h2k9x4mb": sso, "a2k9x4ma": sso}},
		{"no read on the umbrella: no reference at all", readsOnly("acme/web"), map[string]projectwire.Ref{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// closed sorts first by name: the open project must still win a shared room.
			if got := RefFor([]v1alpha1.Project{closed, open}, tc.viewer); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -race -count=1 ./internal/projectview/`
Expected: FAIL to build, `undefined: Viewer`.

- [ ] **Step 3: Write the filter**

Create `internal/projectview/filter.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

// memberClosed is a member issue's closed state, as GitHub and the Project's status spell it.
const memberClosed = "closed"

// Viewer is what one caller may read. An admin reads every repository; anyone else reads the
// repositories CanRead answers true for. The consumer resolves each repository once per request
// and hands the answers over, so the filter stays pure: a missing login, a refusal and a failed
// check all arrive as false.
type Viewer struct {
	Admin   bool
	CanRead func(repository string) bool
}

// reads fails closed: no repository, or no check, reads nothing.
func (v Viewer) reads(repository string) bool {
	if v.Admin {
		return true
	}
	return repository != "" && v.CanRead != nil && v.CanRead(repository)
}

// Live is what only a live room knows of a task, keyed by room id in Filter's argument: its
// status line and whether it waits on the viewer.
type Live struct {
	Status   *projectwire.Status
	NeedsYou bool
}

// Filter is p as v may read it, and whether v may read it at all. Without read on the umbrella's
// repository the project does not exist for v: the zero View and false. A member whose repository
// v cannot read is counted in Restricted and never listed; progress, needs-you and the groups
// cover the visible members only, and the cost is withheld while any member is restricted. Groups
// lead with the umbrella's repository, then go by name; members keep the factory's order. live
// holds the rooms the consumer could read for v, keyed by room id.
func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.View, bool) {
	if !v.reads(p.Spec.Repository) {
		return projectwire.View{}, false
	}
	view := projectwire.View{Schema: projectwire.Schema, ID: p.Name, Title: titleOf(p), URL: p.Status.URL,
		Repository: p.Spec.Repository, Issue: int(p.Spec.Issue), State: stateOf(p),
		ClosedAt: timeOf(p.Status.ClosedAt), ObservedAt: timeOf(p.Status.ObservedAt),
		Unserved: int(p.Status.Unserved), Truncated: int(p.Status.Truncated), Groups: []projectwire.Group{}}
	at := map[string]int{} // a repository's index in view.Groups
	var cost int64
	for _, m := range p.Status.Members {
		if !v.reads(m.Repository) {
			view.Restricted++
			continue
		}
		out := memberOf(m, live)
		view.Progress.Total++
		if out.State == memberClosed {
			view.Progress.Done++
		}
		if out.NeedsYou {
			view.NeedsYou++
		}
		cost += out.CostMicroUSD
		i, seen := at[m.Repository]
		if !seen {
			i = len(view.Groups)
			at[m.Repository] = i
			view.Groups = append(view.Groups, projectwire.Group{Repository: m.Repository})
		}
		view.Groups[i].Members = append(view.Groups[i].Members, out)
	}
	slices.SortStableFunc(view.Groups, func(a, b projectwire.Group) int {
		if home := cmp.Compare(rank(a.Repository != p.Spec.Repository), rank(b.Repository != p.Spec.Repository)); home != 0 {
			return home
		}
		return cmp.Compare(a.Repository, b.Repository)
	})
	if view.Restricted == 0 {
		view.CostMicroUSD = &cost
	}
	return view, true
}

// RowOf is view as a row of the index.
func RowOf(view projectwire.View) projectwire.Row {
	return projectwire.Row{ID: view.ID, Title: view.Title, URL: view.URL, Repository: view.Repository, Issue: view.Issue,
		State: view.State, Repositories: len(view.Groups), Progress: view.Progress, NeedsYou: view.NeedsYou,
		Open: view.Progress.Total - view.Progress.Done}
}

// RefFor maps each room to the project v may see it in: every task of every member v reads, in
// every project whose umbrella v reads. A room's id is its task's name. An open project wins a
// room over a closed one, then the lower id does.
func RefFor(projects []v1alpha1.Project, v Viewer) map[string]projectwire.Ref {
	ordered := slices.Clone(projects)
	slices.SortStableFunc(ordered, func(a, b v1alpha1.Project) int {
		if open := cmp.Compare(rank(stateOf(a) == v1alpha1.ProjectClosed), rank(stateOf(b) == v1alpha1.ProjectClosed)); open != 0 {
			return open
		}
		return cmp.Compare(a.Name, b.Name)
	})
	refs := map[string]projectwire.Ref{}
	for i := range ordered {
		p := &ordered[i]
		if !v.reads(p.Spec.Repository) {
			continue
		}
		ref := projectwire.Ref{ID: p.Name, Title: titleOf(*p)}
		for _, m := range p.Status.Members {
			if !v.reads(m.Repository) {
				continue
			}
			for _, t := range m.Tasks {
				if _, taken := refs[t.Name]; !taken {
					refs[t.Name] = ref
				}
			}
		}
	}
	return refs
}

// memberOf is m on the wire. Its room is its newest task's; its cost is the sum of its tasks';
// it needs the viewer when any of its tasks' rooms does, since an older task can still hold a merge.
func memberOf(m v1alpha1.ProjectMember, live map[string]Live) projectwire.Member {
	out := projectwire.Member{Issue: int(m.Issue), Title: m.Title, URL: m.URL, State: m.State, Project: m.Project}
	for i, t := range m.Tasks {
		out.CostMicroUSD += t.CostMicroUSD
		l, ok := live[t.Name]
		if i == 0 {
			out.Room = t.Name
			if ok {
				out.Status = l.Status
			}
		}
		out.NeedsYou = out.NeedsYou || (ok && l.NeedsYou)
	}
	for _, pr := range m.PullRequests {
		out.PullRequests = append(out.PullRequests, projectwire.PullRequest{Repository: pr.Repository, Number: int(pr.Number),
			State: pr.State, URL: pr.URL})
	}
	return out
}

// titleOf is the umbrella's title, or owner/name#N before the first sync wrote one.
func titleOf(p v1alpha1.Project) string {
	if p.Status.Title != "" {
		return p.Status.Title
	}
	return fmt.Sprintf("%s#%d", p.Spec.Repository, p.Spec.Issue)
}

// stateOf is the umbrella's state: open until a sync says closed.
func stateOf(p v1alpha1.Project) string {
	if p.Status.State == v1alpha1.ProjectClosed {
		return v1alpha1.ProjectClosed
	}
	return v1alpha1.ProjectOpen
}

func timeOf(t *metav1.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// rank orders false before true.
func rank(b bool) int {
	if b {
		return 1
	}
	return 0
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test -race -count=1 ./internal/projectview/`
Expected: `ok`.

- [ ] **Step 5: Add the two packages to the package map**

In `AGENTS.md` (`CLAUDE.md` is a symlink to it), in the first package table, insert these two rows right after the row that starts `` | Viewers | `internal/coordinationwire` ``:

```markdown
| Viewers | `internal/projectwire` | a maku project's filtered view as its JSON reads: `project/v1`, an index row and the reference a room row and `summary/v1` carry; standard library only, so the CLI and the MCP relay share it |
| Viewers | `internal/projectview` | the factory's `Project` objects read live (uncached, get and list) and the pure per-viewer `Filter`: the umbrella's repository gates the project, each member gates on its own, and the unfiltered object never leaves the broker |
```

Run: `bash hack/docs.sh`
Expected: exit 0.

- [ ] **Step 6: Commit**

```bash
git add internal/projectview AGENTS.md
git commit -m "feat(projectview): filter a project per viewer"
```

### Task 4: the index route, the capability and the two pages

**Files:**
- Create: `internal/humanapi/projects.go`
- Test: `internal/humanapi/projects_test.go`
- Modify: `internal/humanapi/server.go` (the `Server` struct, `Routes`), `internal/humanapi/install.go` (`installCapabilities`, `install`), `internal/humanapi/rooms.go` (`roomFilter`, `roomRows`)

**Interfaces:**
- Consumes: `projectview.Filter`, `RowOf`, `RefFor`, `Viewer`, `Live` (Task 3); `(*Server).gate`, `roomRows`, `roomRepoCheckLimit`, `accessWait`, `accessHeader` (existing).
- Produces: `humanapi.Projects` (interface: `List`, `Get`); `Server.Projects`; `GET /api/projects`; UI paths `/projects`, `/projects/{id}`; capability `projects`; unexported `(*Server).projects(ctx)`, `(*Server).projectViewer(ctx, p, repos, known)`, `(*Server).projectLive(ctx, p, projects, viewer)`, `projectRepos(projects)`, `roomFilter.only`, `projectsTTL`, `errNoSuchProject`, `errProjectsUnavailable`.

- [ ] **Step 1: Write the failing tests**

Create `internal/humanapi/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
)

// fakeProjects is the factory's Project objects, as projectview.Source reads them.
type fakeProjects struct {
	mu    sync.Mutex
	items []factoryv1.Project
	err   error
	lists int
}

func (f *fakeProjects) List(context.Context) ([]factoryv1.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.err != nil {
		return nil, f.err
	}
	return f.items, nil
}

func (f *fakeProjects) Get(_ context.Context, id string) (factoryv1.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return factoryv1.Project{}, f.err
	}
	for i := range f.items {
		if f.items[i].Name == id {
			return f.items[i], nil
		}
	}
	return factoryv1.Project{}, projectview.ErrNoProject
}

func (f *fakeProjects) listed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

func projectsOn(f *fakeProjects) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = f }
}

const (
	projectSSO = "k3f7a2qz" // open, its umbrella on Smana/a
	projectOld = "m4g7b3ra" // closed, its umbrella on Smana/a
)

func testMember(repo string, issue int32, state string, tasks ...string) factoryv1.ProjectMember {
	n := strconv.Itoa(int(issue))
	m := factoryv1.ProjectMember{Repository: repo, Issue: issue, Title: "member " + n,
		URL: "https://github.com/" + repo + "/issues/" + n, State: state}
	for _, name := range tasks {
		m.Tasks = append(m.Tasks, factoryv1.ProjectTask{Name: name, CostMicroUSD: 1_500_000})
	}
	return m
}

func testProject(id, repo string, issue int32, state string, members ...factoryv1.ProjectMember) factoryv1.Project {
	n := strconv.Itoa(int(issue))
	at := metav1.NewTime(time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC))
	return factoryv1.Project{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: namespace},
		Spec: factoryv1.ProjectSpec{Repository: repo, Issue: issue},
		Status: factoryv1.ProjectStatus{Title: "Project " + n, URL: "https://github.com/" + repo + "/issues/" + n,
			State: state, ObservedAt: &at, Members: members}}
}

// ssoProjects is an open project whose members' rooms are A (Smana/a, closed issue) and B
// (Smana/b, open issue), and a closed project with one member and no room.
func ssoProjects() *fakeProjects {
	return &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 413, "closed", roomID),
			testMember("Smana/b", 7, "open", roomB)),
		testProject(projectOld, "Smana/a", 300, factoryv1.ProjectClosed,
			testMember("Smana/a", 301, "closed")),
	}}
}

// ssoEnv serves rooms A, B and C and f's projects: dev1 reads Smana/a, dev2 reads Smana/b.
func ssoEnv(t *testing.T, f *fakeProjects, opts ...option) (env, *gitHubWorld) {
	t.Helper()
	w := world(map[string][]string{"Smana/a": {"dev1"}, "Smana/b": {"dev2"}})
	return setup(t, append([]option{abc(t), w.option(), projectsOn(f)}, opts...)...), w
}

func projectRows(t *testing.T, e env, q string, h http.Header) []projectwire.Row {
	t.Helper()
	code, body := get(t, e, "/api/projects"+q, h)
	var rows []projectwire.Row
	if code != http.StatusOK || json.Unmarshal([]byte(body), &rows) != nil {
		t.Fatalf("GET /api/projects%s: %d %s", q, code, body)
	}
	return rows
}

func TestProjectsIndexFiltersPerViewer(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	sso := projectwire.Row{ID: projectSSO, Title: "Project 412", URL: "https://github.com/Smana/a/issues/412",
		Repository: "Smana/a", Issue: 412, State: "open", Repositories: 2, Progress: projectwire.Progress{Done: 1, Total: 2}, Open: 1}
	ssoForDev1 := sso
	ssoForDev1.Repositories, ssoForDev1.Progress, ssoForDev1.Open = 1, projectwire.Progress{Done: 1, Total: 1}, 0
	old := projectwire.Row{ID: projectOld, Title: "Project 300", URL: "https://github.com/Smana/a/issues/300",
		Repository: "Smana/a", Issue: 300, State: "closed", Repositories: 1, Progress: projectwire.Progress{Done: 1, Total: 1}}
	for _, tc := range []struct {
		name string
		h    http.Header
		q    string
		want []projectwire.Row
	}{
		{"an admin sees every member", admin("boss"), "", []projectwire.Row{sso}},
		{"a member counts the repositories they read", header("dev1"), "", []projectwire.Row{ssoForDev1}},
		{"no read on the umbrella's repository hides the project", header("dev2"), "", []projectwire.Row{}},
		{"closed=1 adds the closed projects after the open ones", admin("boss"), "?closed=1", []projectwire.Row{sso, old}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectRows(t, e, tc.q, tc.h); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// The count is the room list's: the split proposal on splitRoom waits on a maintainer.
func TestProjectsIndexCountsWhatNeedsTheViewer(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom), testMember("Smana/a", 50, "open", roomC))}}
	e := setup(t, needsWorld(t, nil), projectsOn(f))
	rows := projectRows(t, e, "", admin("dev"))
	if len(rows) != 1 || rows[0].NeedsYou != 1 || rows[0].Open != 2 {
		t.Fatalf("%+v", rows)
	}
}

func projectsCapability(t *testing.T, e env) bool {
	t.Helper()
	code, body := get(t, e, "/api/install", admin("boss"))
	var got struct {
		Capabilities struct {
			Projects *bool `json:"projects"`
		} `json:"capabilities"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Capabilities.Projects == nil {
		t.Fatalf("GET /api/install: %d %s", code, body)
	}
	return *got.Capabilities.Projects
}

func TestProjectsAreServedOnlyWhileOn(t *testing.T) {
	ui := func(s *Server, _ *fanout.Hub, _ *hubView) { s.UI = assetsFS() }
	on := setup(t, ui, projectsOn(ssoProjects()))
	off := setup(t, ui)
	if !projectsCapability(t, on) || projectsCapability(t, off) {
		t.Fatal("capabilities.projects must follow the wired source")
	}
	for _, path := range []string{"/projects", "/projects/" + projectSSO} {
		if code, _, body := getUI(t, on.ts, path); code != http.StatusOK || body != "<html>" {
			t.Errorf("on, %s: %d %q", path, code, body)
		}
		if code, _, _ := getUI(t, off.ts, path); code != http.StatusNotFound {
			t.Errorf("off, %s: %d", path, code)
		}
	}
	if code, _ := get(t, off, "/api/projects", admin("boss")); code != http.StatusNotFound {
		t.Errorf("off, the API: %d", code)
	}
}

func TestProjectsUnavailableIsA503(t *testing.T) {
	e, _ := ssoEnv(t, &fakeProjects{err: errors.New("apiserver down")})
	if code, body := get(t, e, "/api/projects", admin("boss")); code != http.StatusServiceUnavailable || body != "projects unavailable\n" {
		t.Fatalf("%d %q", code, body)
	}
}

func TestProjectListIsReadOncePerTTL(t *testing.T) {
	f := ssoProjects()
	var mu sync.Mutex
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	})
	projectRows(t, e, "", admin("boss"))
	projectRows(t, e, "", header("dev1"))
	if got := f.listed(); got != 1 {
		t.Fatalf("two reads inside the TTL listed %d times", got)
	}
	mu.Lock()
	now = now.Add(projectsTTL)
	mu.Unlock()
	projectRows(t, e, "", admin("boss"))
	if got := f.listed(); got != 2 {
		t.Fatalf("a read past the TTL listed %d times", got)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestProject' ./internal/humanapi/`
Expected: FAIL to build, `s.Projects undefined` and `undefined: projectsTTL`.

- [ ] **Step 3: Write `internal/humanapi/projects.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
)

// Projects reads the factory's Project objects: an uncached, read-only reader. Its errors wrap
// projectview.ErrNoProject or projectview.ErrProjectsUnavailable. What it returns is unfiltered
// and never leaves this package: every caller goes through projectview.Filter or RefFor.
type Projects interface {
	List(ctx context.Context) ([]factoryv1.Project, error)
	Get(ctx context.Context, id string) (factoryv1.Project, error)
}

// A project route's two refusals. The first is the answer for a missing project and for one the
// caller may not see alike, so neither tells that a project exists.
var (
	errNoSuchProject       = errors.New("no such project")
	errProjectsUnavailable = errors.New("projects unavailable")
)

// projectsTTL is how long one replica keeps the Project list: the room list refreshes every few
// seconds per viewer and stamps a chip per row, and the factory rewrites a Project once a minute
// at most. Visibility is not cached here: it is decided on every request.
var projectsTTL = 5 * time.Second

// projectCache is the Project list as last read. Safe for concurrent use; mu is never held
// across the read. A failed read is not kept.
type projectCache struct {
	mu    sync.Mutex
	at    time.Time
	items []factoryv1.Project
	ok    bool
}

// projects is every Project, at most projectsTTL old. The slice is shared: callers never change
// it. Its one error is errProjectsUnavailable.
func (s *Server) projects(ctx context.Context) ([]factoryv1.Project, error) {
	now := s.now()
	s.projectList.mu.Lock()
	if s.projectList.ok && now.Sub(s.projectList.at) < projectsTTL {
		items := s.projectList.items
		s.projectList.mu.Unlock()
		return items, nil
	}
	s.projectList.mu.Unlock()
	items, err := s.Projects.List(ctx)
	if err != nil {
		s.log().Warn("projects unreadable", "err", err)
		return nil, errProjectsUnavailable
	}
	s.projectList.mu.Lock()
	s.projectList.at, s.projectList.items, s.projectList.ok = now, items, true
	s.projectList.mu.Unlock()
	return items, nil
}

// projectRepos is every repository projects name, once each: the umbrellas' and the members'.
func projectRepos(projects []factoryv1.Project) []string {
	seen := map[string]bool{}
	var out []string
	add := func(repo string) {
		if repo != "" && !seen[repo] {
			seen[repo] = true
			out = append(out, repo)
		}
	}
	for i := range projects {
		add(projects[i].Spec.Repository)
		for _, m := range projects[i].Status.Members {
			add(m.Repository)
		}
	}
	return out
}

// projectViewer is p's standing over repos, for projectview: an admin reads all; anyone else is
// asked about each repository once, through the room gate (D7) on a Room that carries only the
// repository, at most roomRepoCheckLimit at a time. known holds answers this request already has.
// A sponsored principal is a member of no such Room, so it reads none. access is X-Rooms-Access's
// value for p; unverified names the repositories whose check failed, which read as unreadable.
func (s *Server) projectViewer(ctx context.Context, p authn.Principal, repos []string, known map[string]bool) (projectview.Viewer, string, map[string]bool) {
	if !p.Sponsored && s.Groups.IsAdmin(p) {
		return projectview.Viewer{Admin: true}, accessOK, nil
	}
	access := accessOK
	if s.Access == nil || s.Identity == nil {
		access = accessUnverified
	}
	reads := make(map[string]bool, len(repos))
	var ask []string
	for _, repo := range repos {
		if ok, seen := known[repo]; seen {
			reads[repo] = ok
			continue
		}
		ask = append(ask, repo)
	}
	type answer struct {
		v   verdict
		err error
	}
	answers := make([]answer, len(ask))
	actx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	var g errgroup.Group
	g.SetLimit(roomRepoCheckLimit)
	for i, repo := range ask {
		g.Go(func() error {
			answers[i].v, answers[i].err = s.gate(actx, &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Repository: repo}}, p)
			return nil
		})
	}
	_ = g.Wait()
	unverified := map[string]bool{}
	for i, repo := range ask {
		switch {
		case answers[i].v == unlinked:
			access = accessUnlinked
		case answers[i].err != nil:
			s.log().Warn("project access unverified", "repository", repo, "err", answers[i].err)
			unverified[repo] = true
			if access == accessOK {
				access = accessUnverified
			}
		}
		reads[repo] = answers[i].v == admitted
	}
	return projectview.Viewer{CanRead: func(repo string) bool { return reads[repo] }}, access, unverified
}

// projectLive is what only a live room knows of projects' visible members, keyed by room: its
// status line and whether it waits on p. It reads them through roomRows, the room list's own
// builder, so a project page and the room list cannot disagree. Rooms that cannot be read leave
// their members without a status; they never fail the project.
func (s *Server) projectLive(ctx context.Context, p authn.Principal, projects []factoryv1.Project, viewer projectview.Viewer) map[string]projectview.Live {
	only := map[string]bool{}
	for room := range projectview.RefFor(projects, viewer) {
		only[room] = true
	}
	live := map[string]projectview.Live{}
	if len(only) == 0 {
		return live
	}
	rows, _, err := s.roomRows(ctx, p, &roomFilter{only: only})
	if err != nil {
		s.log().Warn("project members' rooms unread", "err", err)
		return live
	}
	for i := range rows {
		l := projectview.Live{NeedsYou: rows[i].NeedsYou > 0}
		if st := rows[i].Status; st != nil {
			l.Status = &projectwire.Status{Kind: st.Kind, Icon: st.Icon, Text: st.Text}
		}
		live[rows[i].ID] = l
	}
	return live
}

// listProjects is GET /api/projects: one row per project the caller may see, the open ones
// unless closed=1 asks for the closed too. X-Rooms-Access says why the list may be short, about
// the caller alone.
func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	all, err := s.projects(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	withClosed := r.URL.Query().Get("closed") == "1"
	var kept []factoryv1.Project
	for i := range all {
		if withClosed || all[i].Status.State != factoryv1.ProjectClosed {
			kept = append(kept, all[i])
		}
	}
	viewer, access, _ := s.projectViewer(ctx, p, projectRepos(kept), nil)
	live := s.projectLive(ctx, p, kept, viewer)
	rows := []projectwire.Row{}
	for i := range kept {
		if view, ok := projectview.Filter(kept[i], viewer, live); ok {
			rows = append(rows, projectview.RowOf(view))
		}
	}
	sortProjectRows(rows)
	w.Header().Set(accessHeader, access)
	writeJSON(w, rows)
}

// sortProjectRows is the index's order: open before closed, then what needs the caller most,
// then by title.
func sortProjectRows(rows []projectwire.Row) {
	closedLast := func(state string) int {
		if state == factoryv1.ProjectClosed {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b projectwire.Row) int {
		return cmp.Or(
			cmp.Compare(closedLast(a.State), closedLast(b.State)),
			cmp.Compare(b.NeedsYou, a.NeedsYou),
			cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)),
			cmp.Compare(a.ID, b.ID),
		)
	})
}
```

- [ ] **Step 4: Wire the field, the routes, the capability and the room filter**

All four edits locate code by identifier; line numbers are today's and may have moved.

In `internal/humanapi/server.go`, in the `Server` struct, right after the `CoordinationViews CoordinationViews` field:

```go
	// Projects reads the factory's Project objects (human.projects.enabled). Nil while the
	// Projects view is off: no project route, no page, and no chip on a room.
	Projects Projects
```

In the same struct, beside the unexported `installCodes installCache` field:

```go
	projectList projectCache // the Project list as last read (projects.go)
```

In `Routes`, right after the line `mux.HandleFunc("GET /api/rooms", s.listRooms)`:

```go
	if s.Projects != nil { // human.projects.enabled: off, the pages and the API are a 404
		mux.Handle("GET /projects", withCSP(index))
		mux.Handle("GET /projects/{id}", withCSP(index))
		mux.HandleFunc("GET /api/projects", s.listProjects)
	}
```

In `internal/humanapi/install.go`, add a field at the end of `installCapabilities`:

```go
	// Projects is the Projects view: on while the broker reads Project objects.
	Projects bool `json:"projects"`
```

and in `install`, add a line to the `&installCapabilities{...}` literal after `Skills: s.skillsEnabled(),`:

```go
			Projects:       s.Projects != nil,
```

In `internal/humanapi/rooms.go`, add a field at the end of `roomFilter`:

```go
	// only, when set, keeps the rooms it names: a project route reads its members' rooms.
	only map[string]bool
```

and in `roomRows`, right after the repository filter (`if f.repo != "" && !strings.EqualFold(repo, f.repo) { continue }`):

```go
		if f.only != nil && !f.only[room.Name] {
			continue
		}
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ && go test -race -count=1 -run 'TestProject|TestInstall|TestUI|TestRoom' ./internal/humanapi/`
Expected: no file listed, then `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi
git commit -m "feat(humanapi): serve the projects index behind the projects capability"
```

### Task 5: `GET /api/projects/{id}`

**Files:**
- Modify: `internal/humanapi/projects.go`, `internal/humanapi/server.go` (`Routes`)
- Test: `internal/humanapi/projects_test.go`

**Interfaces:**
- Consumes: Task 4's helpers; `envelope.ValidID`; `errAccessUnverified` (`internal/humanapi/gate.go`).
- Produces: `GET /api/projects/{id}` answering `projectwire.View`; unexported `(*Server).projectFor(ctx, id, p) (projectwire.View, string, error)`, which phase 3 calls to check a handoff's project.

- [ ] **Step 1: Write the failing tests**

Add `"strings"` and `"github.com/Smana/maku/api/v1alpha1"` to the imports of `internal/humanapi/projects_test.go`, and append:

```go
// projectPage is GET /api/projects/{id} for h: the view, its raw keys and the status.
func projectPage(t *testing.T, e env, id string, h http.Header) (projectwire.View, map[string]json.RawMessage, int) {
	t.Helper()
	code, body := get(t, e, "/api/projects/"+id, h)
	var view projectwire.View
	keys := map[string]json.RawMessage{}
	if code == http.StatusOK && (json.Unmarshal([]byte(body), &view) != nil || json.Unmarshal([]byte(body), &keys) != nil) {
		t.Fatalf("GET /api/projects/%s: %d %s", id, code, body)
	}
	return view, keys, code
}

func groupNames(v projectwire.View) string {
	names := []string{}
	for _, g := range v.Groups {
		names = append(names, g.Repository)
	}
	return strings.Join(names, ",")
}

func TestProjectPageFiltersPerViewer(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	t.Run("an admin reads every group and the cost", func(t *testing.T) {
		view, _, code := projectPage(t, e, projectSSO, admin("boss"))
		if code != http.StatusOK || view.Schema != projectwire.Schema || view.ID != projectSSO || groupNames(view) != "Smana/a,Smana/b" ||
			view.Progress != (projectwire.Progress{Done: 1, Total: 2}) || view.Restricted != 0 ||
			view.CostMicroUSD == nil || *view.CostMicroUSD != 3_000_000 {
			t.Fatalf("%d %+v", code, view)
		}
		if a, b := view.Groups[0].Members[0], view.Groups[1].Members[0]; a.Room != roomID || b.Room != roomB {
			t.Fatalf("rooms %q %q", a.Room, b.Room)
		}
	})
	t.Run("a member's unreadable repository is a count, and the cost is withheld", func(t *testing.T) {
		view, keys, code := projectPage(t, e, projectSSO, header("dev1"))
		if code != http.StatusOK || groupNames(view) != "Smana/a" || view.Restricted != 1 ||
			view.Progress != (projectwire.Progress{Done: 1, Total: 1}) {
			t.Fatalf("%d %+v", code, view)
		}
		if _, has := keys["costMicroUSD"]; has {
			t.Fatal("the cost must be absent while a member is restricted")
		}
	})
	for name, tc := range map[string]struct {
		id string
		h  http.Header
	}{
		"no read on the umbrella's repository": {projectSSO, header("dev2")},
		"a project that does not exist":        {"aaaaaaaa", admin("boss")},
		"an id that is no id":                  {"NOPE", admin("boss")},
	} {
		t.Run(name, func(t *testing.T) {
			if code, body := get(t, e, "/api/projects/"+tc.id, tc.h); code != http.StatusNotFound || body != "no such project\n" {
				t.Fatalf("%d %q", code, body)
			}
		})
	}
}

// A member's status is the room list's row status for the same caller, never a second computation.
func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		a := repoRoom(roomID, "Smana/a")
		a.Status.Task = &v1alpha1.TaskStatus{Phase: "Queued", Issue: 413}
		s.Rooms = roomClient(t, a, repoRoom(roomB, "Smana/b"))
	})
	var want *rowStatus
	for _, r := range rowsFor(t, e, "", admin("boss")) {
		if r.ID == roomID {
			want = r.Status
		}
	}
	if want == nil {
		t.Fatal("the fixture's queued room has no status line")
	}
	view, _, code := projectPage(t, e, projectSSO, admin("boss"))
	if code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	got := view.Groups[0].Members[0].Status
	if got == nil || got.Kind != want.Kind || got.Icon != want.Icon || got.Text != want.Text {
		t.Fatalf("member status %+v, the row's is %+v", got, want)
	}
}

func TestProjectPageFailsClosed(t *testing.T) {
	t.Run("an access check that cannot run is a 503 naming no repository", func(t *testing.T) {
		e, w := ssoEnv(t, ssoProjects())
		w.set(func() { w.down = true })
		if code, body := get(t, e, "/api/projects/"+projectSSO, header("dev1")); code != http.StatusServiceUnavailable || body != reasonAccessUnverified+"\n" {
			t.Fatalf("%d %q", code, body)
		}
		if rows := projectRows(t, e, "", header("dev1")); len(rows) != 0 {
			t.Fatalf("the index must hide what it cannot verify: %+v", rows)
		}
	})
	t.Run("objects that cannot be read are a 503", func(t *testing.T) {
		e, _ := ssoEnv(t, &fakeProjects{err: errors.New("apiserver down")})
		if code, body := get(t, e, "/api/projects/"+projectSSO, admin("boss")); code != http.StatusServiceUnavailable || body != "projects unavailable\n" {
			t.Fatalf("%d %q", code, body)
		}
	})
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestProjectPage|TestProjectMembers' ./internal/humanapi/`
Expected: FAIL, `404 page not found` where a view or `no such project` is wanted.

- [ ] **Step 3: Write the route**

Add `"github.com/Smana/maku/internal/envelope"` to the imports of `internal/humanapi/projects.go`, and append:

```go
// projectRoute is GET /api/projects/{id}: project/v1 as the caller may read it.
func (s *Server) projectRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	view, access, err := s.projectFor(ctx, r.PathValue("id"), p)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, errNoSuchProject) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set(accessHeader, access)
	writeJSON(w, view)
}

// projectFor is project id as p may read it, and X-Rooms-Access's value. It reads the object
// live, never from the list's memo. Its errors: errNoSuchProject for an id that is none, a
// missing project and one whose umbrella p may not read, all alike; errAccessUnverified when the
// check on the umbrella's repository could not run; errProjectsUnavailable.
func (s *Server) projectFor(ctx context.Context, id string, p authn.Principal) (projectwire.View, string, error) {
	if !envelope.ValidID(id) {
		return projectwire.View{}, "", errNoSuchProject
	}
	project, err := s.Projects.Get(ctx, id)
	switch {
	case errors.Is(err, projectview.ErrNoProject):
		return projectwire.View{}, "", errNoSuchProject
	case err != nil:
		s.log().Warn("project unreadable", "project", id, "err", err)
		return projectwire.View{}, "", errProjectsUnavailable
	}
	one := []factoryv1.Project{project}
	viewer, access, unverified := s.projectViewer(ctx, p, projectRepos(one), nil)
	view, ok := projectview.Filter(project, viewer, s.projectLive(ctx, p, one, viewer))
	switch {
	case ok:
		return view, access, nil
	case unverified[project.Spec.Repository]:
		return projectwire.View{}, "", errAccessUnverified
	}
	return projectwire.View{}, "", errNoSuchProject
}
```

In `internal/humanapi/server.go`, inside the `if s.Projects != nil {` block of Task 4, add:

```go
		mux.HandleFunc("GET /api/projects/{id}", s.projectRoute)
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 -run 'TestProject' ./internal/humanapi/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi
git commit -m "feat(humanapi): serve project/v1 per viewer"
```

### Task 6: `human.projects.enabled` and the broker's wiring

**Files:**
- Modify: `internal/config/config.go` (`HumanConfig`), `internal/app/broker.go`
- Test: `internal/config/config_test.go`, `internal/app/broker_test.go`

**Interfaces:**
- Consumes: `projectview.Source` (Task 2), `humanapi.Projects` (Task 4).
- Produces: `config.ProjectsConfig{Enabled bool}`, `HumanConfig.Projects`; `projectViews(cfg config.Config, r client.Reader, ns string) humanapi.Projects` in `internal/app`.

- [ ] **Step 1: Write the failing config test**

Append to `internal/config/config_test.go`:

```go
// human.projects.enabled is off unless a file turns it on, in either mode; a typo fails the load.
func TestLoadProjects(t *testing.T) {
	for _, tc := range []struct {
		name    string
		file    string
		want    bool
		refused bool
	}{
		{name: "absent", file: valid},
		{name: "on", file: valid + "  projects:\n    enabled: true\n", want: true},
		{name: "off", file: valid + "  projects:\n    enabled: false\n"},
		{name: "on in mode local", file: localConfig + "  projects:\n    enabled: true\n", want: true},
		{name: "a misspelt key", file: valid + "  projects:\n    enable: true\n", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(write(t, tc.file))
			if tc.refused {
				if err == nil {
					t.Fatal("an unknown key under human.projects loaded")
				}
				return
			}
			if err != nil || c.Human.Projects.Enabled != tc.want {
				t.Fatalf("enabled %v, err %v", c.Human.Projects.Enabled, err)
			}
		})
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 -run TestLoadProjects ./internal/config/`
Expected: FAIL to build, `c.Human.Projects undefined`.

- [ ] **Step 3: Add the key**

In `internal/config/config.go`, in `HumanConfig`, right after the `Needs NeedsConfig` field:

```go
	// Projects serves the Projects view: GET /api/projects, a project's page, and the project a
	// room row and a room summary name. The broker reads the factory's Project objects in its own
	// namespace. Off unless enabled; the factory must carry projects.label for there to be any.
	Projects ProjectsConfig `json:"projects,omitzero"`
```

and right after the `NeedsConfig` type:

```go
// ProjectsConfig switches the human listener's Projects view. An absent block is off: the view
// lists nothing until the factory mirrors a labelled umbrella issue.
type ProjectsConfig struct {
	Enabled bool `json:"enabled,omitempty"`
}
```

- [ ] **Step 4: Run it to verify it passes**

Run: `go test -race -count=1 -run 'TestLoadProjects|TestHumanLocalMode' ./internal/config/`
Expected: `ok`.

- [ ] **Step 5: Write the failing wiring test**

Append to `internal/app/broker_test.go` (add `"github.com/Smana/maku/internal/projectview"` to its imports):

```go
// The project reader exists only while human.projects.enabled, reading live in the broker's
// namespace.
func TestProjectViewsOnlyWhileOn(t *testing.T) {
	cfg := plannerConfig()
	if projectViews(cfg, nil, "agents") != nil {
		t.Fatal("a reader while off")
	}
	cfg.Human.Projects.Enabled = true
	src, ok := projectViews(cfg, nil, "agents").(projectview.Source)
	if !ok || src.Namespace != "agents" {
		t.Fatalf("%#v", src)
	}
}
```

Run: `go test -race -count=1 -run TestProjectViewsOnlyWhileOn ./internal/app/`
Expected: FAIL to build, `undefined: projectViews`.

- [ ] **Step 6: Wire it**

In `internal/app/broker.go`, add `"github.com/Smana/maku/internal/projectview"` to the imports. Right after the `coordinationViews` function, add:

```go
// projectViews is the human API's project reader: the uncached API reader, since a stale informer
// must never decide what a viewer sees, in the namespace the factory's Project objects share with
// the broker; nil while human.projects.enabled is off, which serves no project route.
func projectViews(cfg config.Config, r client.Reader, ns string) humanapi.Projects {
	if !cfg.Human.Projects.Enabled {
		return nil
	}
	return projectview.Source{Reader: r, Namespace: ns}
}
```

Find the block that begins `if v := coordinationViews(cfg, mgr.GetAPIReader(), ns); v != nil {` and add right after its closing brace:

```go
	if v := projectViews(cfg, mgr.GetAPIReader(), ns); v != nil {
		humans.Projects = v
	}
```

- [ ] **Step 7: Run the tests to verify they pass**

Run: `go build ./... && go test -race -count=1 -run 'TestProjectViewsOnlyWhileOn|TestCoordinationViewsOnlyWhileOn' ./internal/app/`
Expected: `ok`.

- [ ] **Step 8: Commit**

```bash
git add internal/config internal/app
git commit -m "feat(broker): add human.projects.enabled and wire the project reader"
```

### Task 7: charts: RBAC and the shared value

**Files:**
- Modify: `charts/maku/templates/broker-rbac.yaml`, `charts/maku/templates/_helpers.tpl`, `charts/maku/templates/broker-config.yaml`, `charts/maku/values.yaml`, `charts/maku/values.schema.json`, `charts/maku/tests/render.sh`
- Modify: `charts/agent-factory/values.yaml`, `charts/agent-factory/values.schema.json`, `charts/agent-factory/tests/render.sh`, `charts/agent-factory/tests/golden/*.yaml`
- Modify: `charts/maku-factory/templates/configmap.yaml`
- Regenerate: `internal/install/schema/*.json` (`task install:schemas`)

**Interfaces:**
- Consumes: `human.projects.enabled` (Task 6); the factory's `projects.label` (phase 1).
- Produces: chart values `broker.human.projects.enabled` (chart `maku`) and `global.projects.label` (umbrella chart); the `room-broker` Role's `projects` rule.

- [ ] **Step 1: See what phase 1 already threads**

Run: `grep -rn "projects" charts/maku-factory/values.yaml charts/maku-factory/templates/ charts/agent-factory/values.yaml`
Expected: the factory's RBAC rule for `projects` in `charts/maku-factory/templates/`, `global.projects.label` declared in `charts/agent-factory/values.yaml`, and `charts/maku-factory/templates/configmap.yaml` reading `.Values.global.projects.label`. Phase 1 (its Task 3) ships all three, with the umbrella's schema member and the render assertion that the global value becomes the factory's `projects.label`. So this task adds only the broker's half:

- **Skip Step 6** entirely: the value, its schema member and the factory configmap line already exist.
- In Step 2, leave out the two `agent-factory-config` assertions (`global.projects.label is the factory projects.label` and the `no label` one): phase 1 already asserts them. Keep the `room-broker-config` assertion.
- In Step 3, expect no schema refusal of `global.projects`; the other two failures stand.

If the grep shows none of the three (phase 1 was changed before it merged), follow every step as written.

- [ ] **Step 2: Write the failing render assertions**

In `charts/maku/tests/render.sh`, right after the line that asserts `'coordination reads Tasks: get and list only (v4 MR13)'`, add:

```bash
ykind Role 'select(.metadata.namespace==null and .metadata.name=="room-broker") | .rules[] | select(.resources[]=="projects") | (.apiGroups[0] == "maku.ogenki.io" and (.resources|join(",")) == "projects" and (.verbs|sort|join(",")) == "get,list,watch")' 'the Projects view reads Project objects: get, list and watch, never a write'
```

In the same file, right after the line `bad '/learning' --set learning.unknown=true`, add:

```bash
# The Projects view: human.projects is absent by default in both modes; broker.human.projects.enabled
# turns it on in either; under the umbrella chart global.projects.label does, and an explicit false wins.
pjhas='select(.kind=="ConfigMap" and .metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | .human | select(has("projects"))'
pjon='select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | .human.projects.enabled == true'
out="$q"
ynone "$pjhas" 'default, mode local: broker-config omits human.projects'
out="$p"
ynone "$pjhas" 'default, mode oidc: broker-config omits human.projects'
pjl="$(helm template ap . -n maku -f values-quickstart.yaml "${imgs[@]}" --set broker.human.projects.enabled=true)"
out="$pjl"
ykind ConfigMap "$pjon" 'mode local: broker.human.projects.enabled reaches the broker config'
brokercfg "$pjl" >"$tmp/projects-local.yaml"
go run ./tests/loadconfig broker "$tmp/projects-local.yaml" || fail=1
pjo="$(helm template ap . -n agent-system "${imgs[@]}" "${prod[@]}" --set runController.enabled=false --set preflight.enabled=false --set global.projects.label=maku/project)"
out="$pjo"
ykind ConfigMap "$pjon" 'mode oidc: global.projects.label turns human.projects on'
brokercfg "$pjo" >"$tmp/projects-oidc.yaml"
go run ./tests/loadconfig broker "$tmp/projects-oidc.yaml" || fail=1
out="$(helm template ap . -n agent-system "${imgs[@]}" "${prod[@]}" --set runController.enabled=false --set preflight.enabled=false --set global.projects.label=maku/project --set broker.human.projects.enabled=false)"
ynone "$pjhas" 'an explicit broker.human.projects.enabled=false wins over global.projects.label'
bad '/broker/human/projects' --set broker.human.projects.enable=true
```

In `charts/agent-factory/tests/render.sh`, right before the line `[[ $fail == 0 ]] || exit 1`, add:

```bash
# A maku project's label is one value for both halves: the factory's projects.label and the
# broker's human.projects.enabled.
out="$(helm template af . -n maku "${args[@]}" --set global.projects.label=maku/project)"
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | .human.projects.enabled == true' 'global.projects.label turns the Projects view on in the broker'
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .projects.label == "maku/project"' 'global.projects.label is the factory projects.label'
out="$(helm template af . -n maku "${args[@]}")"
ynone 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | .human | select(has("projects"))' 'no label: the Projects view stays off'
ynone 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | select(has("projects"))' 'no label: the factory config carries no projects block'
```

If Step 1 showed that phase 1 renders a `projects` block in the factory config by default, drop the last `ynone` line.

- [ ] **Step 3: Run them to verify they fail**

Run: `bash charts/maku/tests/render.sh; bash charts/agent-factory/tests/render.sh`
Expected: `FAIL: the Projects view reads Project objects...`, `FAIL: mode local: broker.human.projects.enabled reaches the broker config`, and a schema refusal of `global.projects` on the umbrella chart.

- [ ] **Step 4: The broker's Role**

In `charts/maku/templates/broker-rbac.yaml`, in the first `Role` named `room-broker`, right after the `tasks` rule (`verbs: [get, list]`):

```yaml
  # Projects (human.projects.enabled): the human API reads the factory's Project objects live, to
  # filter them per viewer. Never written: the factory owns them.
  - apiGroups: [maku.ogenki.io]
    resources: [projects]
    verbs: [get, list, watch]
```

- [ ] **Step 5: The broker's config key**

In `charts/maku/templates/_helpers.tpl`, right before the line `{{- define "ap.human" -}}` and its leading comment block, add:

```gotemplate
{{/*
human.projects.enabled as the broker reads it: "true" when broker.human.projects.enabled is true,
or when it is unset and the umbrella chart's global.projects.label names a project label (the value
that also sets the factory's projects.label). An explicit false wins. Empty means off.
*/}}
{{- define "ap.projects" -}}
{{- $p := dig "human" "projects" dict (.Values.broker | default dict) -}}
{{- if hasKey $p "enabled" -}}
{{- if $p.enabled }}true{{ end -}}
{{- else if dig "projects" "label" "" (.Values.global | default dict) -}}
true
{{- end -}}
{{- end -}}
```

In the same file, inside `ap.human`, right before its last line `{{- toYaml $h -}}`:

```gotemplate
{{- if include "ap.projects" . }}{{ $_ := set $h "projects" (dict "enabled" true) }}{{ else }}{{ $_ := unset $h "projects" }}{{ end -}}
```

In `charts/maku/templates/broker-config.yaml`, in the `{{- if $local }}` branch of `human:`, right after the `skillRecommendations` block's `{{- end }}`:

```gotemplate
      {{- if include "ap.projects" . }}
      projects:
        enabled: true
      {{- end }}
```

In `charts/maku/values.yaml`, under `broker.human`, after the comment line that starts `# mcp:`:

```yaml
    # projects: {enabled: true} serves the Projects view (docs/concepts/projects.md) in either
    # mode. Under the umbrella chart, global.projects.label turns it on; false here wins.
```

In `charts/maku/values.schema.json`, add this member to `properties.broker.properties.human.properties` (create the `properties` object there if `human` has none):

```json
"projects": {
  "description": "The Projects view: the broker reads the factory's Project objects and serves /api/projects and the project pages.",
  "type": "object",
  "additionalProperties": false,
  "properties": {"enabled": {"type": "boolean"}}
}
```

Run: `jq -e '.properties.broker.properties.human.properties.projects.additionalProperties == false' charts/maku/values.schema.json`
Expected: `true`.

- [ ] **Step 6: The umbrella's shared value**

In `charts/agent-factory/values.yaml`, under `global:`, after the `slack:` block:

```yaml
  # A maku project is a labelled umbrella issue (docs/concepts/projects.md). One label turns the
  # feature on for both halves: the factory's projects.label and the broker's Projects view.
  projects:
    label: ""
```

In `charts/agent-factory/values.schema.json`, add this member to `properties.global.properties`, beside `slack`:

```json
"projects": {
  "description": "A maku project's label: sets the factory's projects.label and turns the broker's human.projects.enabled on. Empty: off.",
  "type": "object",
  "additionalProperties": false,
  "properties": {"label": {"type": "string"}}
}
```

In `charts/maku-factory/templates/configmap.yaml`, right after the first line (`{{- $cfg := deepCopy .Values.config -}}`):

```gotemplate
{{- /* The umbrella chart's global.projects.label names the project label for both halves; a
config.projects.label set on this chart wins. */ -}}
{{- $gl := dig "projects" "label" "" (.Values.global | default dict) -}}
{{- if and $gl (not (dig "projects" "label" "" $cfg)) -}}
{{- $pj := deepCopy (get $cfg "projects" | default dict) -}}
{{- $_ := set $pj "label" $gl -}}
{{- $_ := set $cfg "projects" $pj -}}
{{- end -}}
```

- [ ] **Step 7: Refresh the schema copies and the goldens**

The Role's new rule changes the umbrella's rendered goldens, and nothing else may.

```bash
task install:schemas
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
git diff --stat -- charts/agent-factory/tests/golden internal/install/schema
git diff -- charts/agent-factory/tests/golden | grep '^[+-]' | grep -v '^+++\|^---'
```

Expected: the golden diff adds exactly the `projects` rule (its two comment lines are not rendered) to each golden that holds the `room-broker` Role, and `internal/install/schema/maku.json` and `agent-factory.json` gain the `projects` members.

- [ ] **Step 8: Run the chart checks**

Run: `helm lint --strict charts/maku && bash charts/maku/tests/render.sh && bash charts/maku-factory/tests/render.sh && bash charts/agent-factory/tests/render.sh`
Expected: `PASS`, `PASS`, `agent-factory chart render checks passed`.

- [ ] **Step 9: Commit and open pull request 1**

```bash
git add charts internal/install/schema
git commit -m "feat(charts): grant the broker Project reads and thread global.projects.label"
task check
```

Expected: `task check` exits 0. Then:

```bash
git push -u origin feat/projects-read-model
gh pr create --title "feat(projects): broker read model and routes for the Projects view" --body "$(cat <<'EOF'
## What

Phase 2 of the Projects design, slice 1 of 4: the broker reads the factory's `Project` objects and serves them per viewer.

- `internal/projectwire`: `project/v1`, the index row and the room reference, standard library only.
- `internal/projectview`: an uncached `Source` and the pure per-viewer `Filter`.
- `GET /api/projects`, `GET /api/projects/{id}`, the `/projects` pages and the `projects` capability, all behind `human.projects.enabled` (default off).
- Charts: `get`, `list`, `watch` on `projects` for the broker; `global.projects.label` on the umbrella chart sets the factory's label and turns the view on.

## How it is gated

The umbrella's repository gates the project; each member gates on its own repository. A member the viewer cannot read is a count, and the cost total is withheld. Checks go through the room gate, once per repository per request.

## Testing

`task check`
EOF
)"
```

---

# Pull request 2: rooms integration

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-rooms
```

### Task 8: `roomRow.project` and `project=` on `GET /api/rooms`

**Files:**
- Modify: `internal/humanapi/rooms.go` (`roomRow`, `roomFilter`, `listRooms`, `roomRows`), `internal/humanapi/closedlist.go` (`closedRows`, `closedCount`, `eachClosed`), `internal/humanapi/projects.go`, `internal/humanapi/mcprow_test.go`
- Test: `internal/humanapi/projects_test.go`

**Interfaces:**
- Consumes: `projectview.RefFor`, `(*Server).projects`, `(*Server).projectViewer`, `projectRepos` (Tasks 3 and 4).
- Produces: `roomRow.Project *projectwire.Ref` (`json:"project,omitempty"`); `GET /api/rooms?project=<id>` on the open and the closed view; `roomFilter.project string` and `roomFilter.bare bool`; unexported `(*Server).projectScope(ctx, p, project, known) (map[string]projectwire.Ref, map[string]bool)`. Phase 3's MCP `rooms_list` sets `roomFilter.project`.

- [ ] **Step 1: Write the failing tests**

Add `"slices"` and `"github.com/Smana/maku/internal/envelope"` to the imports of `internal/humanapi/projects_test.go`, and append:

```go
func roomIDs(rows []roomRow) []string {
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestRoomRowsNameTheirProject(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	for _, tc := range []struct {
		name  string
		h     http.Header
		rooms []string
		want  map[string]string // room id to project id
	}{
		{"an admin sees it on both rooms", admin("boss"), []string{roomID, roomB, roomC}, map[string]string{roomID: projectSSO, roomB: projectSSO}},
		{"a member sees it on the rooms they read", header("dev1"), []string{roomID}, map[string]string{roomID: projectSSO}},
		{"no read on the umbrella: the room is listed, its project is not", header("dev2"), []string{roomB}, map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := rowsFor(t, e, "", tc.h)
			if got := roomIDs(rows); !slices.Equal(got, tc.rooms) {
				t.Fatalf("rooms %v, want %v", got, tc.rooms)
			}
			got := map[string]string{}
			for _, r := range rows {
				if r.Project != nil {
					got[r.ID] = r.Project.ID
					if r.Project.Title != "Project 412" {
						t.Errorf("title %q", r.Project.Title)
					}
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("projects %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRoomsProjectFilter(t *testing.T) {
	on, _ := ssoEnv(t, ssoProjects())
	off := setup(t, abc(t), w0().option())
	for _, tc := range []struct {
		name string
		e    env
		id   string
		h    http.Header
		want []string
	}{
		{"the rooms of the project's members", on, projectSSO, admin("boss"), []string{roomID, roomB}},
		{"only the members the caller reads", on, projectSSO, header("dev1"), []string{roomID}},
		{"a project the caller may not see lists nothing", on, projectSSO, header("dev2"), []string{}},
		{"an unknown project lists nothing", on, "aaaaaaaa", admin("boss"), []string{}},
		{"a project whose members have no room lists nothing", on, projectOld, admin("boss"), []string{}},
		{"with the view off, a project names no room", off, projectSSO, admin("boss"), []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := roomIDs(rowsFor(t, tc.e, "?project="+tc.id, tc.h)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// The closed view keeps a project's ended rooms: the factory deleted their Room objects, and the
// Project still names their tasks.
func TestTheClosedListKeepsAProjectsRooms(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2740, "closed", closedRoom))}}
	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, _ *hubView) { s.FactoryPrincipal = "system:factory" })
	closedLog(e.log, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}, "Smana/a")
	rows := rowsFor(t, e, "?closed=1&project="+projectSSO, header("dev1"))
	if len(rows) != 1 || rows[0].ID != closedRoom || rows[0].Project == nil || rows[0].Project.ID != projectSSO {
		t.Fatalf("%+v", rows)
	}
	if rows := rowsFor(t, e, "?closed=1&project=aaaaaaaa", header("dev1")); len(rows) != 0 {
		t.Fatalf("an unknown project lists %+v", rows)
	}
	if rows := rowsFor(t, e, "?closed=1", header("dev1")); len(rows) != 1 || rows[0].Project == nil {
		t.Fatalf("the unfiltered closed view must name the project too: %+v", rows)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestRoomRowsNameTheirProject|TestRoomsProjectFilter|TestTheClosedListKeepsAProjectsRooms' ./internal/humanapi/`
Expected: FAIL to build, `r.Project undefined`.

- [ ] **Step 3: Add `projectScope`**

Append to `internal/humanapi/projects.go`:

```go
// projectScope is what a room list needs of the projects for p: refs, the project each room
// belongs to as p may see it, and only, the rooms of project's visible members when one is named
// (nil when none is). A project that is unknown, invisible to p or unreadable names no room, so
// the list is empty rather than an error that would tell it exists, as repo= with an unreadable
// repository does. known holds the repository answers the caller already has. With the Projects
// view off there are no refs, and a named project names no room.
func (s *Server) projectScope(ctx context.Context, p authn.Principal, project string, known map[string]bool) (map[string]projectwire.Ref, map[string]bool) {
	var only map[string]bool
	if project != "" {
		only = map[string]bool{}
	}
	if s.Projects == nil {
		return nil, only
	}
	all, err := s.projects(ctx)
	if err != nil {
		return nil, only
	}
	viewer, _, _ := s.projectViewer(ctx, p, projectRepos(all), known)
	for i := range all {
		if project == "" || all[i].Name != project {
			continue
		}
		for room := range projectview.RefFor(all[i:i+1], viewer) {
			only[room] = true
		}
	}
	return projectview.RefFor(all, viewer), only
}
```

In the same file, in `projectLive`, change the `roomRows` call so the project routes do not compute the chips they never serve:

```go
	rows, _, err := s.roomRows(ctx, p, &roomFilter{only: only, bare: true})
```

- [ ] **Step 4: Carry the project on a row and filter by it**

All edits locate code by identifier. Add `"github.com/Smana/maku/internal/projectwire"` to the imports of `internal/humanapi/rooms.go` and `internal/humanapi/closedlist.go`.

In `rooms.go`, add a field at the end of `roomRow`, after `Coordination`:

```go
	// Project is the maku project the room's issue belongs to, as this caller may see it
	// (human.projects.enabled). Absent for a room in no project, or in one the caller may not see.
	Project *projectwire.Ref `json:"project,omitempty"`
```

Add two fields at the end of `roomFilter`:

```go
	// project, when set, keeps the rooms of that project's members the caller may see.
	project string
	// bare skips the projects altogether: the project routes read rows for their status alone.
	bare bool
```

In `listRooms`, replace the block from `q := r.URL.Query()` through the end of the `switch` with:

```go
	q := r.URL.Query()
	project := q.Get("project")
	// One filter per read: it memoises the caller's login.
	filter := func() *roomFilter {
		return &roomFilter{repo: q.Get("repo"), mine: q.Get("mine") == "1", needsMe: q.Get("needs_me") == "1", project: project}
	}
	wantClosedCount := q.Get("closed") != "1" && q.Get("closed_count") == "1"
	var (
		rows      []roomRow
		access    string
		err       error
		closedN   int
		closedErr error
	)
	switch {
	case q.Get("closed") == "1": // the sealed rooms, whose Room objects are gone: closedRows
		refs, only := s.projectScope(ctx, p, project, nil)
		rows, access, err = s.closedRows(ctx, p, q.Get("repo"), refs, only)
	case wantClosedCount:
		// closed_count=1 on the default view asks how many rooms the closed view would list (the page's
		// first load, or a new repository filter, not every refresh: each costs the closed view's gates).
		// Run it concurrently with roomRows; a count that cannot be read is left out, never a failed list.
		var g errgroup.Group
		g.Go(func() error {
			rows, access, err = s.roomRows(ctx, p, filter())
			return nil
		})
		g.Go(func() error {
			var only map[string]bool
			if project != "" { // the count is the closed view's under the same project
				_, only = s.projectScope(ctx, p, project, nil)
			}
			closedN, closedErr = s.closedCount(ctx, p, q.Get("repo"), only)
			return nil
		})
		_ = g.Wait()
	default:
		rows, access, err = s.roomRows(ctx, p, filter())
	}
```

In `roomRows`, right before the line `standings := map[string]summary.GitHubStanding{}`:

```go
	// The projects, after the repositories' probes: readable already answers for the rooms'
	// repositories (it is empty for an admin and for a sponsored principal, who are not probed).
	var refs map[string]projectwire.Ref
	var inProject map[string]bool
	if !f.bare {
		refs, inProject = s.projectScope(ctx, p, f.project, readable)
	}
```

Right after the `f.only` check Task 4 added:

```go
		if inProject != nil && !inProject[room.Name] {
			continue
		}
```

Right after the line `row.Step = rowStep(row, repo, first)`:

```go
		if ref, ok := refs[room.Name]; ok {
			row.Project = &ref
		}
```

In `closedlist.go`, replace `closedRows`, `closedCount` and the head of `eachClosed` (their comments stay, with one sentence added to each as below):

```go
// closedRows is GET /api/rooms?closed=1: the sealed rooms p may open, newest first. The factory
// deletes a task's Room once it ends, so the default list, which reads Room objects, never shows
// them. Each goes through readRoom, the gate /r/<id> takes, so a row is exactly a room its URL
// would open. Its access value is the default list's: unverified when a check could not run.
// refs names each room's project; only, when set, keeps the rooms it names (projectScope).
func (s *Server) closedRows(ctx context.Context, p authn.Principal, repo string, refs map[string]projectwire.Ref, only map[string]bool) ([]roomRow, string, error) {
	out := []roomRow{}
	access, err := s.eachClosed(ctx, p, repo, only, func(st store.RoomState, room *v1alpha1.Room, row store.RoomState) {
		r := s.closedRow(ctx, p, st, room, row)
		if ref, ok := refs[r.ID]; ok {
			r.Project = &ref
		}
		out = append(out, r)
	})
	return out, access, err
}

// closedCount is how many rows closedRows would answer p, without reading their task facts: the
// default list's X-Rooms-Closed, so the page can say the closed view holds rooms. It counts only
// rooms that pass readRoom, so it tells nothing of a room p cannot open. only is closedRows's.
func (s *Server) closedCount(ctx context.Context, p authn.Principal, repo string, only map[string]bool) (int, error) {
	n := 0
	_, err := s.eachClosed(ctx, p, repo, only, func(store.RoomState, *v1alpha1.Room, store.RoomState) { n++ })
	return n, err
}
```

`eachClosed` gains the `only` parameter after `repo`:

```go
func (s *Server) eachClosed(ctx context.Context, p authn.Principal, repo string, only map[string]bool,
	fn func(store.RoomState, *v1alpha1.Room, store.RoomState)) (string, error) {
```

and, in its loop, right after the repository check (`if repo != "" && !strings.EqualFold(room.Spec.Repository, repo) { continue }`):

```go
		if only != nil && !only[st.ID] { // after the gate, as every filter: it reveals no room
			continue
		}
```

Add to `eachClosed`'s comment: `only, when set, keeps the rooms it names.`

In `internal/humanapi/mcprow_test.go`, the text view does not show the project yet (phase 3 carries it), so list it as JSON-only:

```go
var roomRowOnlyFields = []string{"Owner", "Driver", "DataClass", "You", "Status", "ClosedAt", "Project"}
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `gofmt -l internal/humanapi/ && go build ./... && go test -race -count=1 -run 'TestRoom|TestProject|TestTheClosedList|TestAClosedRoom|TestViewRow' ./internal/humanapi/`
Expected: no file listed, then `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi
git commit -m "feat(humanapi): name a room's project and filter the room list by project"
```

### Task 9: `project=` on `GET /api/needs` and `status.project` in `summary/v1`

**Files:**
- Modify: `internal/humanapi/needs.go` (`needsFilter`, `needsScan`, `needsRoute`), `internal/humanapi/summary.go` (`summaryOf`), `internal/humanapi/projects.go`, `internal/summary/summary.go` (`Summary.Status`)
- Test: `internal/humanapi/projects_test.go`, `internal/summary/summary_test.go`

**Interfaces:**
- Consumes: `(*Server).projectScope` (Task 8), `projectwire.Ref` (Task 1).
- Produces: `GET /api/needs?project=<id>`; `needsFilter.project string` (phase 3's `inbox` sets it); `summary.Summary.Status.Project *projectwire.Ref` (`json:"project,omitempty"`), filled by the broker when the caller may see the project.

- [ ] **Step 1: Write the failing tests**

Append to `internal/humanapi/projects_test.go`:

```go
func TestNeedsProjectFilter(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom))}}
	e := setup(t, needsOn, needsWorld(t, nil), projectsOn(f))
	for _, tc := range []struct {
		name string
		q    string
		want []string
	}{
		{"no filter: every room's needs", "", []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}},
		{"a project: the needs of its members' rooms", "?project=" + projectSSO, []string{"26zfnuxm/plan_confirmation/2238"}},
		{"an unknown project: nothing, and no error", "?project=aaaaaaaa", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, code := needsOf(t, e, tc.q, admin("dev"))
			if keys := needKeys(got.Items); code != http.StatusOK || !slices.Equal(keys, tc.want) {
				t.Fatalf("%d %v, want %v", code, keys, tc.want)
			}
		})
	}
}

// summaryProject is the project GET /api/rooms/{id}/summary names for h.
func summaryProject(t *testing.T, e env, room string, h http.Header) *projectwire.Ref {
	t.Helper()
	code, body := get(t, e, "/api/rooms/"+room+"/summary", h)
	var got struct {
		Status struct {
			Project *projectwire.Ref `json:"project"`
		} `json:"status"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("summary of %s: %d %s", room, code, body)
	}
	return got.Status.Project
}

func TestSummaryNamesTheRoomsProject(t *testing.T) {
	// elsewhere: room A's issue sits under an umbrella on Smana/b, which dev1 cannot read.
	elsewhere := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/b", 9, factoryv1.ProjectOpen,
		testMember("Smana/a", 413, "open", roomID))}}
	for _, tc := range []struct {
		name string
		f    *fakeProjects
		h    http.Header
		want *projectwire.Ref
	}{
		{"a reader of the umbrella's repository", ssoProjects(), header("dev1"), &projectwire.Ref{ID: projectSSO, Title: "Project 412"}},
		{"an admin", elsewhere, admin("boss"), &projectwire.Ref{ID: projectSSO, Title: "Project 9"}},
		{"a reader of the room who may not see the umbrella", elsewhere, header("dev1"), nil},
		{"a room in no project", &fakeProjects{}, header("dev1"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := ssoEnv(t, tc.f)
			if got := summaryProject(t, e, roomID, tc.h); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	t.Run("with the view off", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		if got := summaryProject(t, setup(t, abc(t), w.option()), roomID, header("dev1")); got != nil {
			t.Fatalf("got %+v", got)
		}
	})
}
```

Append to `internal/summary/summary_test.go`, which is package `summary_test` and already imports `encoding/json`, `strings` and the `summary` package (add `"github.com/Smana/maku/internal/projectwire"` to its imports):

```go
// status.project is the server's to set: the fold never writes it, and it is absent until then.
func TestStatusProjectIsAbsentUntilSet(t *testing.T) {
	var s summary.Summary
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"project"`) {
		t.Fatalf("a summary with no project says %s", raw)
	}
	s.Status.Project = &projectwire.Ref{ID: "k3f7a2qz", Title: "SSO for tenants"}
	if raw, err = json.Marshal(s); err != nil || !strings.Contains(string(raw), `"project":{"id":"k3f7a2qz","title":"SSO for tenants"}`) {
		t.Fatalf("%v %s", err, raw)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -race -count=1 -run 'TestStatusProject' ./internal/summary/ ; go test -race -count=1 -run 'TestNeedsProjectFilter|TestSummaryNamesTheRoomsProject' ./internal/humanapi/`
Expected: `internal/summary` fails to build (`s.Status.Project undefined`); in `internal/humanapi`, the project case of `TestNeedsProjectFilter` lists both needs and `TestSummaryNamesTheRoomsProject` gets `nil`.

- [ ] **Step 3: Add `status.project` to the summary**

In `internal/summary/summary.go`, add `"github.com/Smana/maku/internal/projectwire"` to the imports, and in `Summary`'s `Status` struct, right after the `Repository` field:

```go
		// Project is the maku project the room's issue belongs to, as the caller may see it. The
		// server sets it from the Project objects; the fold never does. Absent for a room in no
		// project, or in one the caller may not see.
		Project *projectwire.Ref `json:"project,omitempty"`
```

`projectwire` imports the standard library only, so `internal/summary` stays Kubernetes-free.

- [ ] **Step 4: Fill it, and filter the needs**

Append to `internal/humanapi/projects.go`:

```go
// projectRefFor is the project room belongs to, as p may see it. Only the projects that hold the
// room are checked, so a summary costs the checks of its own project's repositories.
func (s *Server) projectRefFor(ctx context.Context, room string, p authn.Principal) (projectwire.Ref, bool) {
	if s.Projects == nil {
		return projectwire.Ref{}, false
	}
	all, err := s.projects(ctx)
	if err != nil {
		return projectwire.Ref{}, false
	}
	var holding []factoryv1.Project
	for i := range all {
		if slices.ContainsFunc(all[i].Status.Members, func(m factoryv1.ProjectMember) bool {
			return slices.ContainsFunc(m.Tasks, func(t factoryv1.ProjectTask) bool { return t.Name == room })
		}) {
			holding = append(holding, all[i])
		}
	}
	if len(holding) == 0 {
		return projectwire.Ref{}, false
	}
	viewer, _, _ := s.projectViewer(ctx, p, projectRepos(holding), nil)
	ref, ok := projectview.RefFor(holding, viewer)[room]
	return ref, ok
}
```

In `internal/humanapi/summary.go`, in `summaryOf`, right after the block that sets `view.Status.Repository`:

```go
	if ref, ok := s.projectRefFor(ctx, id, p); ok {
		view.Status.Project = &ref
	}
```

In `internal/humanapi/needs.go`, add a field to `needsFilter`, after `room, repo string`:

```go
	// project, when set, keeps the rooms of that project's members the caller may see.
	project string
```

In `needsScan`, right before the line `for i := range rooms.Items {`:

```go
	var inProject map[string]bool
	if f.project != "" {
		_, inProject = s.projectScope(ctx, p, f.project, nil)
	}
```

and right after the repository filter in that loop (`if f.repo != "" && !strings.EqualFold(repo, f.repo) { continue }`):

```go
		if inProject != nil && !inProject[room.Name] {
			continue
		}
```

In `needsRoute`, the scan's filter gains the parameter:

```go
	items, unread, _, access, err := s.needsScan(ctx, p, needsFilter{room: q.Get("room"), repo: q.Get("repo"), project: q.Get("project")})
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go build ./... && go test -race -count=1 ./internal/summary/ && go test -race -count=1 -run 'TestNeeds|TestSummary|TestProject|TestRoom' ./internal/humanapi/`
Expected: `ok` twice.

- [ ] **Step 6: Commit and open pull request 2**

```bash
git add internal/humanapi internal/summary
git commit -m "feat(humanapi): filter needs by project and name the project in summary/v1"
task check
```

Expected: `task check` exits 0. Then:

```bash
git push -u origin feat/projects-rooms
gh pr create --title "feat(projects): name a room's project and filter rooms and needs by project" --body "$(cat <<'EOF'
## What

Phase 2 of the Projects design, slice 2 of 4.

- `GET /api/rooms` rows carry `project: {id, title}`, and `summary/v1` carries `status.project`, both only when the caller may see the project.
- `project=<id>` on `GET /api/rooms` (open and closed views) and on `GET /api/needs` keeps the rooms of the project's members the caller may see.

## Behaviour worth a look

An unknown project, or one the caller may not see, lists nothing with a `200`, as `repo=` with an unreadable repository does. With `human.projects.enabled` off, nothing changes: no field, and a `project=` names no room.

## Testing

`task check`
EOF
)"
```

---

# Pull request 3: web

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-web
```

Every web task rebuilds the committed bundle, so each commit passes `task ui:check`. The build comes before the tests: `web/test/assets.test.ts` compares `dist/assets/app.css` with a fresh build.

### Task 10: the fifth header link

**Files:**
- Modify: `web/src/settingslink.ts`, `web/src/install-banner.ts` (`InstallCapabilities`), `web/src/icons.ts` (`paths`), `web/src/app.css` (the header link rules), `web/DESIGN.md` (Navigation)
- Test: `web/test/settings-link.test.ts`, `web/test/icons.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: the `projects` capability of `GET /api/install` (Task 4).
- Produces: `NavSection` gains `"projects"`; `InstallCapabilities.projects?: boolean`; icon name `"folder"`; the `a.projects-link` header link.

- [ ] **Step 1: Write the failing tests**

In `web/test/settings-link.test.ts`, replace the test `"mounts Rooms · Routines · Policies · Learning in fixed order using one single /api/install probe"` with:

```ts
  it("mounts Rooms · Projects · Routines · Policies · Learning in fixed order using one single /api/install probe", async () => {
    const requested: string[] = [];
    const get = installFetch({ projects: true, routines: true, policies: true, approvalMemory: true, learning: true }, requested);
    const host = document.createElement("div");
    const nav = mountPrimaryNav(host, "rooms", get);
    expect(nav.tagName).toBe("NAV");
    expect(nav.className).toBe("primary-nav");
    expect(nav.getAttribute("aria-label")).toBe("Primary");
    const links = [...nav.querySelectorAll<HTMLAnchorElement>("a")];
    expect(links.map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
      ["Rooms", "/"],
      ["Projects", "/projects"],
      ["Routines", "/routines"],
      ["Policies", "/policies"],
      ["Learning", "/learning"],
    ]);
    expect(links[0].getAttribute("aria-current")).toBe("page");
    expect(links[0].querySelector("svg")?.getAttribute("class")).toBe("icon icon-rooms");
    expect(links[1].querySelector("svg")?.getAttribute("class")).toBe("icon icon-folder");
    expect(links[3].querySelector("svg")?.getAttribute("class")).toBe("icon icon-shield");
    expect(links.map((a) => a.hidden)).toEqual([false, true, true, true, true]);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(links.every((a) => !a.hidden)).toBe(true);
    expect(requested).toEqual(["/api/install"]);
  });

  it("shows Projects only when the install has the projects capability", async () => {
    const cases: [Record<string, boolean>, boolean][] = [[{ projects: true }, false], [{ projects: false }, true], [{}, true]];
    for (const [caps, hidden] of cases) {
      const nav = mountPrimaryNav(document.createElement("div"), "rooms", installFetch(caps));
      await new Promise((resolve) => setTimeout(resolve, 0));
      const a = nav.querySelector<HTMLAnchorElement>("a.projects-link")!;
      expect([JSON.stringify(caps), a.hidden]).toEqual([JSON.stringify(caps), hidden]);
      expect(a.previousElementSibling?.classList.contains("rooms-link")).toBe(true);
    }
  });
```

In the test `"keeps the active section visible immediately even if the install probe fails"`, add a first entry to its list of sections:

```ts
      ["projects", "a.projects-link"],
```

Rename the test `"leaves all four primary links un-marked when System is active"` to `"leaves all five primary links un-marked when System is active"`.

In the test `"uses the header's foreground on Policies and System links, never a muted/surface colour"`, add after `expect(primaryRule).toContain(".policies-link");`:

```ts
    expect(primaryRule).toContain(".projects-link");
```

In `web/test/icons.test.ts`, in the test that lists `["gear", "shield", "rooms", "play", "pause"]`, add `"folder"` to the list.

- [ ] **Step 2: Run them to verify they fail**

Run: `(cd web && npx vitest run test/settings-link.test.ts test/icons.test.ts)`
Expected: FAIL: four links where five are wanted, and a type error on `"folder"`.

- [ ] **Step 3: Add the icon, the capability and the link**

In `web/src/icons.ts`, add to `paths`, right after the `rooms` entry:

```ts
  // A project: one folder, drawn like the other header icons.
  folder: ["M1.75 4.5A1.5 1.5 0 0 1 3.25 3h3l1.5 1.75h5A1.5 1.5 0 0 1 14.25 6.25v5.25a1.5 1.5 0 0 1-1.5 1.5h-9.5a1.5 1.5 0 0 1-1.5-1.5z"],
```

In `web/src/install-banner.ts`, add a member to `InstallCapabilities`:

```ts
  projects?: boolean; // the Projects view: /projects and the project a room names
```

In `web/src/settingslink.ts`, replace the header comment's second and third lines, the `NavSection` type, `navItem`'s `iconName` parameter type, `applyCapabilities` and `mountPrimaryNav` with:

```ts
// The primary navigation, System utility link, and skip link shared across page headers:
// Rooms · Projects · Routines · Policies · Learning plus the always-visible System gear icon,
// driven by a single GET /api/install capability probe on the 16×16 1.5 px icon grid.
```

```ts
export type NavSection = "rooms" | "projects" | "routines" | "policies" | "learning" | "system";
```

```ts
function navItem(cls: string, href: string, iconName: "rooms" | "folder" | "clock" | "shield" | "book", text: string, current: boolean, visible: boolean): HTMLAnchorElement {
```

```ts
function applyCapabilities(
  caps: InstallCapabilities,
  current: NavSection,
  projects: HTMLAnchorElement,
  routines: HTMLAnchorElement,
  policies: HTMLAnchorElement,
  learning: HTMLAnchorElement,
): void {
  if (current !== "projects") projects.hidden = !caps.projects;
  if (current !== "routines") routines.hidden = !caps.routines;
  const hasPolicies = Boolean(caps.policies || caps.approvalMemory);
  if (current !== "policies") policies.hidden = !hasPolicies;
  if (!caps.policies && caps.approvalMemory) policies.href = "/policies/approval-memory";
  else if (caps.policies) policies.href = "/policies";
  // Learning holds two tabs with their own switches: Lessons (learning.enabled) and Skills (a
  // factory). Skills alone still reaches the page, on its own tab, so a stopped skill can be resumed.
  if (current !== "learning") learning.hidden = !(caps.learning || caps.skills);
  learning.href = !caps.learning && caps.skills ? "/learning?tab=skills" : "/learning";
}

// mountPrimaryNav mounts the five top-level destinations in fixed order inside a Primary landmark,
// marking the active section with aria-current="page", keeping it visible even if its probe fails,
// seeding optional links synchronously from sessionStorage when available, and reconciling from
// GET /api/install.
export function mountPrimaryNav(host: HTMLElement, current: NavSection, get: typeof fetch = fetch): HTMLElement {
  const nav = document.createElement("nav");
  nav.className = "primary-nav";
  nav.setAttribute("aria-label", "Primary");

  const rooms = navItem("rooms-link", "/", "rooms", "Rooms", current === "rooms", true);
  const projects = navItem("projects-link", "/projects", "folder", "Projects", current === "projects", current === "projects");
  const routines = navItem("routines-link", "/routines", "clock", "Routines", current === "routines", current === "routines");
  const policies = navItem("policies-link", "/policies", "shield", "Policies", current === "policies", current === "policies");
  const learning = navItem("learning-link", "/learning", "book", "Learning", current === "learning", current === "learning");

  const cached = cachedCapabilities(get);
  if (cached) applyCapabilities(cached, current, projects, routines, policies, learning);

  nav.append(rooms, projects, routines, policies, learning);
  host.append(nav);

  void fetchInstall(get).then((info) => {
    const caps = info?.capabilities;
    if (!caps) return;
    applyCapabilities(caps, current, projects, routines, policies, learning);
  });

  return nav;
}
```

- [ ] **Step 4: Style the link like its four siblings**

Run: `grep -n "routines-link" web/src/app.css`
Expected: four selector lists (the base rule, the `.header-actions` margin rule, `:hover`, `:focus-visible`) and one comment. In each list, add the `.projects-link` twin right after the `.rooms-link` one, so they read:

```css
/* Unified primary navigation in the page header: Rooms · Projects · Routines · Policies · Learning + System gear. */
```

```css
.page-header .rooms-link, .page-header .projects-link, .page-header .routines-link, .page-header .policies-link, .page-header .learning-link {
```

```css
.page-header .header-actions .rooms-link, .page-header .header-actions .projects-link, .page-header .header-actions .routines-link,
.page-header .header-actions .policies-link, .page-header .header-actions .learning-link { margin-left: 0; }
.page-header .rooms-link:hover, .page-header .projects-link:hover, .page-header .routines-link:hover, .page-header .policies-link:hover, .page-header .learning-link:hover, .page-header .system-link:hover {
```

```css
.page-header .rooms-link:focus-visible, .page-header .projects-link:focus-visible, .page-header .routines-link:focus-visible, .page-header .policies-link:focus-visible, .page-header .learning-link:focus-visible, .page-header .system-link:focus-visible {
```

The declarations inside each rule do not change. If the `grep` shows a fifth list that names `.rooms-link` beside `.routines-link`, give it the same twin.

- [ ] **Step 5: Update the design system**

In `web/DESIGN.md`, under `### Navigation`, replace the `**Primary nav:**` bullet's opening, from `- **Primary nav:**` through `when lessons or skills are (linking to its Skills tab when only skills are)); the`, with:

```markdown
- **Primary nav:** one horizontal link group (`.primary-nav`) inside `.page-header .header-actions`
  across every route (`Rooms`, `Projects`, `Routines`, `Policies`, `Learning`), each with its
  1.5 px-stroke icon and full header foreground ink, driven by a single `GET /api/install`
  capability probe (`Rooms` always shown; `Projects`, `Routines` and `Policies` shown when their
  capability is enabled, `Learning` when lessons or skills are (linking to its Skills tab when
  only skills are)); the
```

The rest of the bullet (`active section takes a ...`) stays.

- [ ] **Step 6: Build, then run the type check and the whole web suite**

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add web/src web/test web/DESIGN.md internal/humanapi/ui/dist
git commit -m "feat(web): add the Projects header link behind its capability"
```

### Task 11: the projects index

**Files:**
- Create: `web/src/projects.ts`
- Test: `web/test/projects.test.ts`
- Modify: `web/src/summary.ts` (`usd`, `spendWords`), `web/src/main.ts`, `web/src/app.css`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `mountShell`, `Shell` (`web/src/shell.ts`, phase 0); `cell` (`web/src/rooms-table.ts`, phase 0); `mountAutoRefresh`, `AutoRefreshOptions`; `api`, `SignInRequired`; `GET /api/projects` (Task 4).
- Produces: `mountProjects(app: HTMLElement, get?: typeof fetch, theme?: ThemeController, refresh?: AutoRefreshOptions): Promise<void>`; `progressWords(p: ProjectProgress): string`; types `ProjectProgress`, `ProjectRow`; `usd(micro: number): string` exported from `web/src/summary.ts`.

- [ ] **Step 1: Write the failing tests**

Create `web/test/projects.test.ts`:

```ts
// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountProjects, progressWords, type ProjectRow } from "../src/projects";
import { usd } from "../src/summary";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

// fake answers each path with a fresh Response, /api/install with the projects capability, and
// anything else with a 404. seen collects the paths asked.
function fake(routes: Record<string, () => Response>, seen: string[] = []): typeof fetch {
  return ((input: RequestInfo | URL) => {
    const url = String(input);
    seen.push(url);
    if (url === "/api/install") return Promise.resolve(json({ unsafe: [], capabilities: { projects: true } }));
    return Promise.resolve(routes[url]?.() ?? new Response("", { status: 404 }));
  }) as typeof fetch;
}

// A refresh control whose timers fire by hand: fires.at(-1)!() runs the next refresh.
function manual() {
  const fires: (() => void)[] = [];
  return { fires, refresh: { clock: { now: () => 0, set: (f: () => void) => fires.push(f), clear: () => {} }, store: localStorage } };
}

const row = (over: Partial<ProjectRow> = {}): ProjectRow => ({
  id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform",
  issue: 412, state: "open", repositories: 2, progress: { done: 4, total: 6 }, needsYou: 1, open: 2, ...over,
});

afterEach(() => {
  history.replaceState(null, "", "/");
  document.querySelector(".skip-link")?.remove();
});

describe("usd and progressWords", () => {
  it("say dollars and cents, and done of total", () => {
    expect([usd(8420000), usd(0), usd(5000)]).toEqual(["$8.42", "$0.00", "$0.01"]);
    expect(progressWords({ done: 4, total: 6 })).toBe("4 of 6");
  });
});

describe("mountProjects", () => {
  it("lists each project with its repositories, progress, needs-you and open count", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    const seen: string[] = [];
    const rows = [row(), row({ id: "m4g7b3ra", title: "<img src=x onerror=alert(1)>", issue: 300, needsYou: 0 })];
    await mountProjects(app, fake({ "/api/projects": () => json(rows) }, seen));
    expect(app.querySelector("h1")?.textContent).toBe("Projects");
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
    expect(document.title).toBe("Maku projects");
    const table = app.querySelector("table.project-index")!;
    expect(table.getAttribute("aria-label")).toBe("Projects");
    expect([...table.querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Project", "Repositories", "Progress", "Needs you", "Open"]);
    const trs = [...table.querySelectorAll("tbody tr")];
    expect(trs).toHaveLength(2);
    const link = trs[0].querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/projects/k3f7a2qz", "SSO for tenants"]);
    expect(trs[0].querySelector(".project-issue")?.textContent).toBe("acme/platform#412");
    expect([...trs[0].querySelectorAll("td")].slice(1).map((td) => td.textContent)).toEqual(["2", "4 of 6", "1", "2"]);
    expect(trs[0].querySelector(".needs-pill")?.textContent).toBe("1");
    expect(trs[1].querySelector(".needs-pill")).toBeNull();
    // A title is GitHub's text, never markup.
    expect(trs[1].querySelector("a.task-link")?.textContent).toBe("<img src=x onerror=alert(1)>");
    expect(app.querySelector("img")).toBeNull();
    expect(seen).toContain("/api/projects");
  });

  it("binds the Closed toggle to ?closed=1", async () => {
    history.replaceState(null, "", "/projects?closed=1");
    const app = document.createElement("div");
    const seen: string[] = [];
    const get = fake({ "/api/projects?closed=1": () => json([row({ state: "closed" })]), "/api/projects": () => json([]) }, seen);
    await mountProjects(app, get);
    const box = app.querySelector<HTMLInputElement>('input[name="closed"]')!;
    expect(box.checked).toBe(true);
    expect(seen).toContain("/api/projects?closed=1");
    expect(app.querySelector("tbody .chip")?.textContent).toBe("Closed");
    box.click();
    await vi.waitFor(() => expect(app.querySelector("tbody td")?.textContent).toMatch(/^No open projects/));
    expect(location.search).toBe("");
    expect(seen.filter((u) => u.startsWith("/api/projects")).at(-1)).toBe("/api/projects");
    box.click();
    await vi.waitFor(() => expect(app.querySelectorAll("tbody a.task-link")).toHaveLength(1));
    expect(location.search).toBe("?closed=1");
  });

  it("says why when there is none, with or without the closed ones", async () => {
    for (const [search, path, want] of [
      ["", "/api/projects", /^No open projects/],
      ["?closed=1", "/api/projects?closed=1", /^No projects yet/],
    ] as const) {
      history.replaceState(null, "", `/projects${search}`);
      const app = document.createElement("div");
      await mountProjects(app, fake({ [path]: () => json([]) }));
      const td = app.querySelector("tbody td")!;
      expect(td.textContent).toMatch(want);
      expect(td.getAttribute("colspan")).toBe("5");
    }
  });

  it("says why when the list cannot be read, and recovers on the next refresh", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    const m = manual();
    let down = true;
    await mountProjects(app, fake({ "/api/projects": () => (down ? new Response("", { status: 503 }) : json([row()])) }), undefined, m.refresh);
    expect(app.querySelector(".notice")?.textContent).toBe("The project list is unavailable (503).");
    down = false;
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelectorAll("tbody a.task-link")).toHaveLength(1));
    expect(app.querySelector(".notice")?.textContent).toBe("");
  });

  it("says a failed fetch in words, never a blank page", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    await mountProjects(app, (() => Promise.reject(new TypeError("Failed to fetch"))) as typeof fetch);
    expect(app.querySelector(".notice")?.textContent).toBe("The project list is unavailable: Failed to fetch");
    expect(app.querySelector("h1")?.textContent).toBe("Projects");
  });
});
```

- [ ] **Step 2: Run them to verify they fail**

Run: `(cd web && npx vitest run test/projects.test.ts)`
Expected: FAIL: `../src/projects` cannot be resolved.

- [ ] **Step 3: Export the money helper**

In `web/src/summary.ts`, add right above the comment that introduces `spendWords`:

```ts
// usd is micro-dollars as dollars and cents: "$8.42".
export function usd(micro: number): string {
  return `$${(micro / 1e6).toFixed(2)}`;
}
```

and delete the local closure inside `spendWords`:

```ts
  const usd = (micro: number) => `$${(micro / 1e6).toFixed(2)}`;
```

- [ ] **Step 4: Write the index**

Create `web/src/projects.ts`:

```ts
// SPDX-License-Identifier: Apache-2.0

// The Projects view: the index of the maku projects the viewer may read (/projects) and one
// project's page (/projects/{id}), both on the shared shell. A project is a GitHub umbrella issue
// and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
// start nothing. Titles come from GitHub and are set as text, never as markup.

import { api, SignInRequired } from "./api";
import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
import { el } from "./controls";
import { cell } from "./rooms-table";
import { mountShell } from "./shell";
import type { ThemeController } from "./theme";

export interface ProjectProgress { done: number; total: number }

// One row of GET /api/projects (docs/reference/api.md): the counts cover the members the viewer sees.
export interface ProjectRow {
  id: string; title: string; url: string; repository: string; issue: number; state: string;
  repositories: number; progress: ProjectProgress; needsYou: number; open: number;
}

// progressWords is the closed members over the visible ones, in words: no bar to misread.
export function progressWords(p: ProjectProgress): string {
  return `${p.done} of ${p.total}`;
}

const INDEX_COLUMNS = ["Project", "Repositories", "Progress", "Needs you", "Open"];

function indexRow(row: ProjectRow): HTMLTableRowElement {
  // The link is stretched over its row in CSS (.task-link::after), as a room's is.
  const name = cell("td", el("a", { className: "task-link", href: `/projects/${encodeURIComponent(row.id)}`, textContent: row.title }));
  if (row.state === "closed") name.append(" ", el("span", { className: "chip chip-phase", textContent: "Closed" }));
  name.append(" ", el("span", { className: "project-issue", textContent: `${row.repository}#${row.issue}` }));
  const needs = cell("td");
  if (row.needsYou > 0) needs.append(el("span", { className: "needs-pill", textContent: String(row.needsYou), title: `${row.needsYou} need you` }));
  const tr = el("tr", { className: "room-row" });
  tr.append(name, cell("td", String(row.repositories)), cell("td", progressWords(row.progress)), needs, cell("td", String(row.open)));
  return tr;
}

// mountProjects renders /projects: one table of the projects the viewer may read, the open ones
// unless the Closed toggle (bound to ?closed=1) asks for the closed too. It refreshes on its own,
// as the room list does; refresh carries that control's clock and storage, for tests. A list that
// cannot be read says why beside the toggle and keeps the last rows.
export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController,
  refresh: AutoRefreshOptions = {}): Promise<void> {
  const shell = mountShell(app, { section: "projects", title: "Projects", get, theme });
  document.title = "Maku projects";
  const closed = el("input", { type: "checkbox", name: "closed", checked: new URLSearchParams(location.search).get("closed") === "1" });
  const closedLabel = el("label");
  closedLabel.append(closed, " Closed");
  const notice = el("span", { className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const tools = el("div", { className: "list-tools" });
  tools.append(closedLabel, notice);

  const table = el("table", { className: "rooms project-table project-index" });
  table.setAttribute("aria-label", "Projects");
  const head = document.createElement("tr");
  head.append(...INDEX_COLUMNS.map((h) => cell("th", h)));
  const thead = document.createElement("thead");
  thead.append(head);
  const tbody = document.createElement("tbody");
  table.append(thead, tbody);
  shell.main.append(tools, table);

  // fill leaves the DOM, and so the focus, alone when a refresh changes nothing.
  let shown = "";
  const fill = (rows: ProjectRow[]) => {
    const key = JSON.stringify([closed.checked, rows]);
    if (key === shown) return;
    shown = key;
    if (rows.length > 0) {
      tbody.replaceChildren(...rows.map(indexRow));
      return;
    }
    const td = cell("td", closed.checked ? "No projects yet. A maintainer makes one by labelling an umbrella issue on GitHub."
      : "No open projects. A maintainer makes one by labelling an umbrella issue on GitHub.");
    td.setAttribute("colspan", String(INDEX_COLUMNS.length));
    const tr = document.createElement("tr");
    tr.append(td);
    tbody.replaceChildren(tr);
  };

  let seq = 0; // a slow answer to the other toggle state never overwrites a newer one
  const refetch = async (): Promise<boolean> => {
    const mark = ++seq;
    try {
      const r = await api(closed.checked ? "/api/projects?closed=1" : "/api/projects", {}, get);
      if (!r.ok) {
        if (mark === seq) notice.textContent = `The project list is unavailable (${r.status}).`;
        return false;
      }
      const rows = (await r.json()) as ProjectRow[];
      if (mark === seq) {
        notice.textContent = "";
        fill(rows);
      }
      return true;
    } catch (e) {
      if (mark === seq) {
        notice.textContent = e instanceof SignInRequired ? "signing in again…"
          : `The project list is unavailable: ${e instanceof Error ? e.message : String(e)}`;
      }
      return false;
    }
  };
  // click, not change: a checkbox's change event needs a connected element; click fires either way.
  closed.addEventListener("click", () => {
    const p = new URLSearchParams(location.search);
    if (closed.checked) p.set("closed", "1");
    else p.delete("closed");
    const qs = p.toString();
    try { history.replaceState(null, "", qs ? `${location.pathname}?${qs}` : location.pathname); } catch { /* restricted origin */ }
    void refetch();
  });
  mountAutoRefresh(tools, refetch, refresh);
  await refetch();
}
```

- [ ] **Step 5: Route `/projects`**

In `web/src/main.ts`, add the import:

```ts
import { mountProjects } from "./projects";
```

and, in the dispatch chain, right before the last line (`else void listRooms(app, fetch, {}, theme);`):

```ts
else if (pathname === "/projects") void mountProjects(app, fetch, theme);
```

- [ ] **Step 6: Style the index**

In `web/src/app.css`, find the phone rule of the room list (`grep -n "not(.settings-table)" web/src/app.css`): its four selectors read `table.rooms:not(.settings-table)`. Change each of the four to `table.rooms:not(.settings-table):not(.project-table)`, so a project table keeps its own columns. Then add, right after that `@media (max-width: 600px) { ... }` block:

```css
/* Projects (projects.ts). The index and a project's member tables are rooms tables: the same
   card, the same stretched row link, the same status line. Their first column is the name. */
.rooms.project-table th:first-child, .rooms.project-table .room-row td:first-child { width: auto; white-space: normal; }
.project-index .project-issue { color: var(--muted-foreground); font-size: var(--text-small); white-space: nowrap; }
@media (max-width: 600px) {
  /* A phone keeps the project, its progress and what needs you. */
  .project-index th:nth-child(2), .project-index td:nth-child(2),
  .project-index th:nth-child(5), .project-index td:nth-child(5) { display: none; }
}
```

- [ ] **Step 7: Build, then run the type check and the whole web suite**

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass, `vocabulary.test.ts` and `type-scale.test.ts` included.

- [ ] **Step 8: Commit**

```bash
git add web/src web/test internal/humanapi/ui/dist
git commit -m "feat(web): add the projects index"
```

### Task 12: the project page

**Files:**
- Modify: `web/src/projects.ts`, `web/src/main.ts`, `web/src/app.css`
- Test: `web/test/projects.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `mountShell` with `crumbs` (phase 0: the breadcrumb is the header's first child, its last crumb a `span[aria-current="page"]`); `statusCell`, `RowStatus` (`web/src/rooms-table.ts`); `safeLink`, `ago`, `usd` (`web/src/summary.ts`); `renderFetchError` (`web/src/controls.ts`); `GET /api/projects/{id}` (Task 5).
- Produces: `mountProject(app: HTMLElement, id: string, get?: typeof fetch, theme?: ThemeController, refresh?: AutoRefreshOptions, now?: () => number): Promise<void>`; `projectRoute(pathname: string): { id?: string } | null`; `staleWords(observedAt: string | undefined, nowMs: number): string`; `STALE_MS`; `projectId`; types `ProjectView`, `ProjectGroup`, `ProjectMember`, `ProjectPullRequest`. Phase 3 adds the New task button to `mountProject`.

- [ ] **Step 1: Write the failing tests**

In `web/test/projects.test.ts`, replace the import of `../src/projects` with:

```ts
import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectRow, type ProjectView } from "../src/projects";
```

and append:

```ts
const view = (over: Partial<ProjectView> = {}): ProjectView => ({
  schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412",
  repository: "acme/platform", issue: 412, state: "open", observedAt: "2026-12-16T10:02:11Z",
  progress: { done: 1, total: 3 }, needsYou: 1, costMicroUSD: 8420000, restricted: 0, unserved: 0, truncated: 0,
  groups: [
    { repository: "acme/platform", members: [
      { issue: 413, title: "OIDC client", url: "https://github.com/acme/platform/issues/413", state: "open", room: "h2k9x4mb",
        status: { kind: "running", icon: "●", text: "Implementing" }, needsYou: true, costMicroUSD: 2310000,
        pullRequests: [
          { repository: "acme/platform", number: 420, state: "open", url: "https://github.com/acme/platform/pull/420" },
          { repository: "acme/web", number: 77, state: "merged", url: "https://github.com/acme/web/pull/77" },
        ] },
      { issue: 414, title: "<b>Docs</b>", url: "https://github.com/acme/platform/issues/414", state: "closed", needsYou: false, costMicroUSD: 0 },
    ] },
    { repository: "acme/web", members: [
      { issue: 9, title: "Tenant picker", url: "https://github.com/acme/web/issues/9", state: "open", needsYou: false, costMicroUSD: 0, project: "n5h7c4sb" },
    ] },
  ],
  ...over,
});

const NOW = Date.parse("2026-12-16T10:03:00Z"); // 49 s after the fixture's observedAt

async function page(answer: ProjectView | (() => Response), now = NOW, refresh = {}): Promise<HTMLElement> {
  const app = document.createElement("div");
  const route = typeof answer === "function" ? answer : () => json(answer);
  await mountProject(app, "k3f7a2qz", fake({ "/api/projects/k3f7a2qz": route }), undefined, refresh, () => now);
  return app;
}

describe("projectRoute", () => {
  it("names the index, a project, and nothing else", () => {
    expect(projectRoute("/projects")).toEqual({});
    expect(projectRoute("/projects/k3f7a2qz")).toEqual({ id: "k3f7a2qz" });
    expect(projectRoute("/projects/NOPE")).toEqual({ id: "NOPE" }); // the page says there is no such project
    expect(projectRoute("/projects/k3f7a2qz/more")).toBeNull();
    expect(projectRoute("/")).toBeNull();
    expect(projectRoute("/r/k3f7a2qz")).toBeNull();
  });
});

describe("staleWords", () => {
  it("speaks only when the data is older than three poll periods, or was never synced", () => {
    const at = "2026-12-16T10:02:11Z";
    expect(staleWords(at, Date.parse(at) + 180_000)).toBe("");
    expect(staleWords(at, Date.parse(at) + 300_000)).toBe("Last synced 5 min ago: the factory has not refreshed this project since.");
    expect(staleWords(undefined, NOW)).toBe("The factory has not synced this project yet.");
    expect(staleWords("not a date", NOW)).toBe("");
  });
});

describe("mountProject", () => {
  it("mounts on the shell with a breadcrumb back to the index", async () => {
    const app = await page(view());
    expect(app.querySelector("h1")?.textContent).toBe("SSO for tenants");
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
    const crumb = app.querySelector(".page-header > .breadcrumb")!;
    expect(crumb.querySelector("a")?.getAttribute("href")).toBe("/projects");
    expect(crumb.querySelector('[aria-current="page"]')?.textContent).toBe("SSO for tenants");
    expect(document.title).toBe("SSO for tenants · Maku projects");
  });

  it("heads the page with progress, what needs you, the cost and the umbrella issue", async () => {
    const app = await page(view());
    const line = app.querySelector(".project-summary")!;
    expect(line.querySelector(".project-progress")?.textContent).toBe("1 of 3 done");
    expect(line.querySelector(".needs-pill")?.textContent).toBe("1 needs you");
    expect(line.querySelector(".project-cost")?.textContent).toBe("Cost $8.42");
    const umbrella = line.querySelector<HTMLAnchorElement>(".project-umbrella a")!;
    expect([umbrella.textContent, umbrella.getAttribute("href")]).toEqual(["acme/platform#412", "https://github.com/acme/platform/issues/412"]);
    expect(app.querySelector(".project-stale")).toBeNull();
    const two = await page(view({ needsYou: 2, costMicroUSD: undefined, state: "closed" }));
    expect(two.querySelector(".project-summary .needs-pill")?.textContent).toBe("2 need you");
    expect(two.querySelector(".project-cost")).toBeNull();
    expect(two.querySelector(".project-summary .chip")?.textContent).toBe("Closed");
  });

  it("groups the members by repository, one table each", async () => {
    const app = await page(view());
    expect([...app.querySelectorAll(".project-group h2")].map((h) => h.textContent)).toEqual(["acme/platform", "acme/web"]);
    const tables = [...app.querySelectorAll("table.project-members")];
    expect(tables.map((t) => t.getAttribute("aria-label"))).toEqual(["Members in acme/platform", "Members in acme/web"]);
    expect([...tables[0].querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Issue", "Status", "Pull requests", "Cost"]);
    expect(tables[0].querySelectorAll("tbody tr")).toHaveLength(2);
  });

  it("links a member with a task to its room, with the room's status, pull requests and cost", async () => {
    const app = await page(view());
    const tr = app.querySelector("table.project-members tbody tr")!;
    expect(tr.className).toBe("room-row");
    const link = tr.querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/r/h2k9x4mb", "#413 OIDC client"]);
    expect(tr.querySelector(".needs-pill")?.textContent).toBe("Needs you");
    expect(tr.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
    expect(tr.querySelector(".row-status-words")?.textContent).toBe("Implementing");
    const prs = [...tr.querySelectorAll(".pr-link")];
    expect(prs.map((p) => [p.querySelector("a")?.textContent, p.querySelector("a")?.getAttribute("href"), p.querySelector(".pr-state")?.textContent])).toEqual([
      ["#420", "https://github.com/acme/platform/pull/420", "open"],
      ["acme/web#77", "https://github.com/acme/web/pull/77", "merged"],
    ]);
    // A pull request link is not the row's stretched link: it stays clickable above it.
    expect(prs[0].querySelector("a")?.classList.contains("task-link")).toBe(false);
    expect(tr.lastElementChild?.textContent).toBe("$2.31");
  });

  it("links a member without a task to GitHub, with the issue's state", async () => {
    const app = await page(view());
    const tr = app.querySelectorAll("table.project-members tbody tr")[1];
    expect(tr.className).toBe("");
    const link = tr.querySelector<HTMLAnchorElement>("a")!;
    expect([link.getAttribute("href"), link.textContent, link.target]).toEqual(["https://github.com/acme/platform/issues/414", "#414 <b>Docs</b>", "_blank"]);
    expect(app.querySelector("b")).toBeNull();
    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Closed");
    expect(tr.lastElementChild?.textContent).toBe("—");
  });

  it("links a member that is itself a project to that project", async () => {
    const app = await page(view());
    const tr = app.querySelectorAll("table.project-members")[1].querySelector("tbody tr")!;
    expect(tr.querySelector("a.task-link")?.getAttribute("href")).toBe("/projects/n5h7c4sb");
    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Open");
  });

  it("counts below the groups what the viewer cannot see, in singular and plural", async () => {
    for (const [counts, want] of [
      [{ restricted: 0, unserved: 0, truncated: 0 }, null],
      [{ restricted: 1, unserved: 0, truncated: 0 }, "1 member you cannot see (the cost total is withheld)"],
      [{ restricted: 0, unserved: 1, truncated: 1 }, "1 member in a repository this factory does not serve · 1 member beyond the 100 shown"],
      [{ restricted: 2, unserved: 3, truncated: 4 },
        "2 members you cannot see (the cost total is withheld) · 3 members in repositories this factory does not serve · 4 members beyond the 100 shown"],
    ] as const) {
      const app = await page(view(counts));
      expect(app.querySelector(".project-footer")?.textContent ?? null).toBe(want);
    }
  });

  it("says so when the data is old, and when no member is visible", async () => {
    const old = await page(view(), Date.parse("2026-12-16T10:07:11Z"));
    expect(old.querySelector(".project-stale")?.textContent).toBe("Last synced 5 min ago: the factory has not refreshed this project since.");
    expect(old.querySelector(".project-stale")?.getAttribute("role")).toBe("status");
    const empty = await page(view({ groups: [], progress: { done: 0, total: 0 }, needsYou: 0 }));
    expect(empty.querySelector(".project-empty")?.textContent).toMatch(/^No members you can see yet/);
    expect(empty.querySelector("table")).toBeNull();
  });

  it("says a missing project, and asks nothing for an id that is none", async () => {
    const app = await page(() => new Response("no such project\n", { status: 404 }));
    expect(app.querySelector("h1")?.textContent).toBe("Project");
    expect(app.querySelector(".project-empty")?.textContent).toMatch(/^No such project, or one you cannot read/);
    expect(app.querySelector(".project-empty a")?.getAttribute("href")).toBe("/projects");
    const seen: string[] = [];
    const bad = document.createElement("div");
    await mountProject(bad, "NOPE", fake({}, seen));
    expect(bad.querySelector(".project-empty")).not.toBeNull();
    expect(seen.filter((u) => u.startsWith("/api/projects"))).toEqual([]);
  });

  it("says an unavailable project beside Retry, which loads it", async () => {
    let down = true;
    const app = await page(() => (down ? new Response("", { status: 503 }) : json(view())));
    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("This project is unavailable (503).");
    down = false;
    app.querySelector<HTMLButtonElement>(".fetch-error button")!.click();
    await vi.waitFor(() => expect(app.querySelector(".project-summary")).not.toBeNull());
    expect(app.querySelector(".fetch-error")).toBeNull();
  });

  it("refreshes in place: the title, the rows, and a notice when a refresh fails", async () => {
    const m = manual();
    let answer: () => Response = () => json(view());
    const app = await page(() => answer(), NOW, m.refresh);
    answer = () => json(view({ title: "SSO for every tenant", progress: { done: 2, total: 3 } }));
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("SSO for every tenant"));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done");
    expect(app.querySelector('.breadcrumb [aria-current="page"]')?.textContent).toBe("SSO for every tenant");
    answer = () => new Response("", { status: 503 });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toBe("This project is unavailable (503)."));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done"); // the last view stays
  });
});
```

- [ ] **Step 2: Run them to verify they fail**

Run: `(cd web && npx vitest run test/projects.test.ts)`
Expected: FAIL: `mountProject`, `projectRoute` and `staleWords` are not exported.

- [ ] **Step 3: Write the page**

In `web/src/projects.ts`, replace the imports with:

```ts
import { api, SignInRequired } from "./api";
import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
import { el, renderFetchError } from "./controls";
import { cell, statusCell, type RowStatus } from "./rooms-table";
import { mountShell } from "./shell";
import { ago, safeLink, usd } from "./summary";
import type { ThemeController } from "./theme";
```

and append:

```ts
export interface ProjectPullRequest { repository: string; number: number; state: string; url: string }

// A member of a project: room is its newest task's room, status that room's status line (absent
// once the room is gone), project the id of a nested project when the member is itself an umbrella.
export interface ProjectMember {
  issue: number; title: string; url: string; state: string; room?: string; status?: RowStatus; needsYou: boolean;
  pullRequests?: ProjectPullRequest[]; costMicroUSD: number; project?: string;
}

export interface ProjectGroup { repository: string; members: ProjectMember[] }

// project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero.
export interface ProjectView {
  schema: "project/v1"; id: string; title: string; url: string; repository: string; issue: number; state: string;
  closedAt?: string; observedAt?: string; progress: ProjectProgress; needsYou: number; costMicroUSD?: number;
  restricted: number; unserved: number; truncated: number; groups: ProjectGroup[];
}

// A project's id, as the broker names it.
export const projectId = /^[a-z2-7]{8}$/;

// The factory syncs a project every minute by default, and rewrites an unchanged one every second
// pass (phase 1): only past three periods does the page say its age.
export const STALE_MS = 180_000;

// projectRoute reads a path of the Projects view: {} for the index, {id} for a project's page
// (any single segment: the page itself says when it is no project), null for any other path.
export function projectRoute(pathname: string): { id?: string } | null {
  if (pathname === "/projects") return {};
  const m = pathname.match(/^\/projects\/([^/]+)$/);
  return m ? { id: m[1] } : null;
}

// staleWords is the note above the members when the data is old; empty while it is fresh.
export function staleWords(observedAt: string | undefined, nowMs: number): string {
  if (!observedAt) return "The factory has not synced this project yet.";
  const t = Date.parse(observedAt);
  if (isNaN(t) || nowMs - t <= STALE_MS) return "";
  return `Last synced ${ago(observedAt, nowMs)}: the factory has not refreshed this project since.`;
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

// footerWords is the line below the groups: the members the viewer cannot see, those outside this
// factory and those beyond the cap. Empty when all three are zero.
function footerWords(v: ProjectView): string {
  const parts: string[] = [];
  if (v.restricted > 0) parts.push(`${count(v.restricted, "member", "members")} you cannot see (the cost total is withheld)`);
  if (v.unserved > 0) parts.push(count(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
  if (v.truncated > 0) parts.push(`${count(v.truncated, "member", "members")} beyond the 100 shown`);
  return parts.join(" · ");
}

const MEMBER_COLUMNS = ["Issue", "Status", "Pull requests", "Cost"];

function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
  const text = [`#${m.issue}`, m.title].filter(Boolean).join(" ");
  const tr = document.createElement("tr");
  const name = cell("td");
  // A nested project opens its own page and a member with a task its room, through the row's
  // stretched link; any other member is the issue on GitHub.
  const inside = m.project ? `/projects/${encodeURIComponent(m.project)}` : m.room ? `/r/${encodeURIComponent(m.room)}` : "";
  if (inside) {
    tr.className = "room-row";
    name.append(el("a", { className: "task-link", href: inside, textContent: text }));
  } else {
    name.append(safeLink(text, m.url));
  }
  if (m.needsYou) name.append(" ", el("span", { className: "needs-pill", textContent: "Needs you" }));
  const prs = cell("td");
  const links = el("span", { className: "pr-links" });
  for (const pr of m.pullRequests ?? []) {
    const one = el("span", { className: "pr-link" });
    one.append(safeLink(pr.repository === repository ? `#${pr.number}` : `${pr.repository}#${pr.number}`, pr.url), " ",
      el("span", { className: "pr-state", textContent: pr.state }));
    links.append(one);
  }
  if (links.childElementCount > 0) prs.append(links);
  // The room's status line when it has one, else the issue's own state as a chip.
  tr.append(name, statusCell(m.status, m.state === "closed" ? "Closed" : "Open"), prs, cell("td", m.costMicroUSD > 0 ? usd(m.costMicroUSD) : "—"));
  return tr;
}

function groupSection(g: ProjectGroup): HTMLElement {
  const table = el("table", { className: "rooms project-table project-members" });
  table.setAttribute("aria-label", `Members in ${g.repository}`);
  const head = document.createElement("tr");
  head.append(...MEMBER_COLUMNS.map((h) => cell("th", h)));
  const thead = document.createElement("thead");
  thead.append(head);
  const tbody = document.createElement("tbody");
  tbody.append(...g.members.map((m) => memberRow(m, g.repository)));
  table.append(thead, tbody);
  const section = el("section", { className: "project-group" });
  section.append(el("h2", { textContent: g.repository }), table);
  return section;
}

// projectBody is the page under its header: the totals, the staleness note, one section per
// repository, and the counts of what is not listed.
function projectBody(v: ProjectView, nowMs: number): Node[] {
  const summary = el("p", { className: "project-summary" });
  summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
  if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: count(v.needsYou, "needs you", "need you") }));
  if (v.costMicroUSD !== undefined) {
    const cost = el("span", { className: "project-cost" });
    cost.append(el("span", { className: "fact-label", textContent: "Cost" }), ` ${usd(v.costMicroUSD)}`);
    summary.append(cost);
  }
  if (v.state === "closed") summary.append(el("span", { className: "chip", textContent: "Closed" }));
  const umbrella = el("span", { className: "project-umbrella" });
  umbrella.append(safeLink(`${v.repository}#${v.issue}`, v.url));
  summary.append(umbrella);
  const out: Node[] = [summary];
  const stale = staleWords(v.observedAt, nowMs);
  if (stale) {
    const p = el("p", { className: "project-stale", textContent: stale });
    p.setAttribute("role", "status");
    out.push(p);
  }
  if (v.groups.length === 0) {
    out.push(el("p", { className: "project-empty", textContent: "No members you can see yet. Add sub-issues to the umbrella issue on GitHub." }));
  }
  out.push(...v.groups.map(groupSection));
  const foot = footerWords(v);
  if (foot) out.push(el("p", { className: "project-footer", textContent: foot }));
  return out;
}

// mountProject renders /projects/{id}: the shell with a breadcrumb back to the index, the totals,
// and the members grouped by repository. The project is read before the shell is mounted, so the
// header carries its title from the first paint. A project that is missing, or that the viewer may
// not read, is one message; one that cannot be read is an error beside Retry. It refreshes on its
// own (refresh carries that control's clock and storage, and now the page's clock, for tests).
export async function mountProject(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController,
  refresh: AutoRefreshOptions = {}, now: () => number = Date.now): Promise<void> {
  type Read = { view: ProjectView } | { missing: true } | { error: string };
  const read = async (): Promise<Read> => {
    if (!projectId.test(id)) return { missing: true };
    try {
      const r = await api(`/api/projects/${encodeURIComponent(id)}`, {}, get);
      if (r.status === 404) return { missing: true };
      if (!r.ok) return { error: `This project is unavailable (${r.status}).` };
      return { view: (await r.json()) as ProjectView };
    } catch (e) {
      return { error: e instanceof SignInRequired ? "signing in again…" : `This project is unavailable: ${e instanceof Error ? e.message : String(e)}` };
    }
  };
  const first = await read();
  const title = "view" in first ? first.view.title : "Project";
  const shell = mountShell(app, { section: "projects", title, crumbs: [{ label: "Projects", href: "/projects" }, { label: title }], get, theme });
  document.title = "Maku projects";
  if ("missing" in first) {
    const p = el("p", { className: "project-empty", textContent: "No such project, or one you cannot read. " });
    p.append(el("a", { href: "/projects", textContent: "All projects" }));
    shell.main.append(p);
    return;
  }
  if ("error" in first) {
    shell.main.append(renderFetchError(first.error, () => void mountProject(app, id, get, theme, refresh, now)));
    return;
  }
  const notice = el("span", { className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const tools = el("div", { className: "list-tools" });
  tools.append(notice);
  const body = el("div", { className: "project" });
  shell.main.append(tools, body);
  const h1 = shell.header.querySelector("h1");
  const crumb = shell.header.querySelector('.breadcrumb [aria-current="page"]');
  // paint leaves the DOM, and so the focus, alone when a refresh changes nothing.
  let shown = "";
  const paint = (v: ProjectView) => {
    document.title = `${v.title} · Maku projects`;
    if (h1) h1.textContent = v.title;
    if (crumb) crumb.textContent = v.title;
    const at = now();
    const key = JSON.stringify([v, staleWords(v.observedAt, at)]);
    if (key === shown) return;
    shown = key;
    body.replaceChildren(...projectBody(v, at));
  };
  paint(first.view);
  mountAutoRefresh(tools, async () => {
    const next = await read();
    if ("view" in next) {
      notice.textContent = "";
      paint(next.view);
      return true;
    }
    notice.textContent = "missing" in next ? "This project is gone, or you can no longer read it." : next.error;
    return false;
  }, refresh);
}
```

- [ ] **Step 4: Route `/projects/{id}`**

In `web/src/main.ts`, replace the import of Task 11 with:

```ts
import { mountProject, mountProjects, projectRoute } from "./projects";
```

add, right after the line `const m = pathname.match(/^\/r\/([a-z2-7]{8})$/);`:

```ts
const project = projectRoute(pathname);
```

and replace Task 11's dispatch line (`else if (pathname === "/projects") void mountProjects(app, fetch, theme);`) with:

```ts
else if (project) void (project.id === undefined ? mountProjects(app, fetch, theme) : mountProject(app, project.id, fetch, theme));
```

- [ ] **Step 5: Style the page**

In `web/src/app.css`, right after the `.project-index .project-issue` rule of Task 11 (before its `@media` block), add:

```css
.project { padding-bottom: var(--space-8); }
.project-summary { display: flex; flex-wrap: wrap; gap: 4px 16px; align-items: center; margin: 0; padding: 0 16px; }
.project-summary .project-progress { font-weight: 700; }
.project-summary .needs-pill { background: var(--warning); color: var(--warning-solid-foreground); border-radius: 999px; padding: 2px 10px; font-weight: 700; font-size: var(--text-small); }
.project-summary .fact-label { color: var(--muted-foreground); }
.project-stale { margin: 0; padding: 8px 16px 0; color: var(--warning-foreground); font-size: var(--text-small); }
.project-group h2 { margin: var(--space-6) 16px var(--space-2); font-size: var(--text-body); line-height: var(--leading-body); font-weight: 700; }
.project-members .needs-pill { margin-left: 8px; }
.project-members .pr-links { display: inline-flex; flex-wrap: wrap; gap: 4px 12px; }
.project-members .pr-state { color: var(--muted-foreground); font-size: var(--text-small); }
.project-footer, .project-empty { margin: 0; padding: 12px 16px 0; color: var(--muted-foreground); font-size: var(--text-small); }
.project-empty a { color: var(--link); }
```

and add, inside Task 11's `@media (max-width: 600px)` block for the projects:

```css
  /* A member keeps its issue, its status and its pull requests. */
  .project-members th:nth-child(4), .project-members td:nth-child(4) { display: none; }
```

- [ ] **Step 6: Build, then run the type check and the whole web suite**

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add web/src web/test internal/humanapi/ui/dist
git commit -m "feat(web): add the project page"
```

### Task 13: the project on a room row, in the list's filters and on the room page

**Files:**
- Modify: `web/src/rooms-table.ts` (`RoomRow`, `roomRow`), `web/src/view.ts` (`RoomFilters`, `roomsURL`, `listRooms`), `web/src/summary.ts` (`Summary`), `web/src/strip.ts` (`chips`), `web/src/app.css`
- Test: `web/test/view.test.ts`, `web/test/strip.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `roomRow.project` and `project=` (Task 8), `status.project` (Task 9).
- Produces: `RoomRow.project?: { id: string; title: string }`; `RoomFilters.project?: string`; `Summary["status"]["project"]?: { id: string; title: string }`; the `a.chip-project` row chip, the `.chip-filter` filter chip and the strip's `.chip-project`.

Phase 0 moved the table's code. Every step here locates code by function or identifier name, never by line number.

- [ ] **Step 1: Write the failing tests**

In `web/test/view.test.ts`, inside `describe("listRooms", ...)`, append:

```ts
  it("shows a row's project as a chip that links to it, beside the row's own link", async () => {
    const el = app();
    const rows = [
      { id: "3kq7x2ma", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 4, project: { id: "k3f7a2qz", title: "<b>SSO</b>" } },
      { id: "4kq7x2mb", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 2 },
    ];
    await listRooms(el, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
    const chips = el.querySelectorAll<HTMLAnchorElement>("tbody a.chip-project");
    expect(chips).toHaveLength(1);
    expect([chips[0].getAttribute("href"), chips[0].textContent]).toEqual(["/projects/k3f7a2qz", "<b>SSO</b>"]);
    expect(el.querySelector("tbody b")).toBeNull();
    // Not the stretched link: app.css lifts every other link of a row above it.
    expect(chips[0].classList.contains("task-link")).toBe(false);
    expect(chips[0].closest("td")?.querySelector("a.task-link")?.getAttribute("href")).toBe("/r/3kq7x2ma");
  });

  it("reads ?project= into the request, shows it as a removable chip, and drops it on remove", async () => {
    history.replaceState(null, "", "/?project=k3f7a2qz");
    try {
      const seen: string[] = [];
      const rows = [{ id: "3kq7x2ma", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 4, project: { id: "k3f7a2qz", title: "SSO for tenants" } }];
      const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response(JSON.stringify(rows))); }) as unknown as typeof fetch;
      const el = app();
      await listRooms(el, get);
      const asked = () => seen.filter((u) => u.startsWith("/api/rooms"));
      expect(asked()[0]).toBe("/api/rooms?closed_count=1&project=k3f7a2qz");
      const chip = el.querySelector<HTMLElement>(".list-tools .chip-filter")!;
      expect(chip.hidden).toBe(false);
      expect(chip.textContent).toBe("Project: SSO for tenants ");
      const remove = chip.querySelector<HTMLButtonElement>("button")!;
      expect(remove.getAttribute("aria-label")).toBe("Remove the project filter");
      remove.click();
      // Without the project the closed rooms are counted again: the count was the project's.
      await vi.waitFor(() => expect(asked().at(-1)).toBe("/api/rooms?closed_count=1"));
      expect(chip.hidden).toBe(true);
      expect(location.search).toBe("");
    } finally {
      history.replaceState(null, "", "/");
    }
  });

  it("shows no project chip without the filter, and ignores a ?project= that is no id", async () => {
    history.replaceState(null, "", "/?project=NOPE");
    try {
      const seen: string[] = [];
      const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response("[]")); }) as unknown as typeof fetch;
      const el = app();
      await listRooms(el, get);
      expect(seen.find((u) => u.startsWith("/api/rooms"))).toBe("/api/rooms?closed_count=1");
      expect(el.querySelector<HTMLElement>(".list-tools .chip-filter")?.hidden).toBe(true);
    } finally {
      history.replaceState(null, "", "/");
    }
  });
```

In `web/test/strip.test.ts`, append:

```ts
describe("the strip's project chip", () => {
  it("links the room's project, as text, and shows none without one", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ project: { id: "k3f7a2qz", title: "<b>SSO</b>" } }) }));
    const a = h.querySelector<HTMLAnchorElement>(".chip-project a")!;
    expect([a.getAttribute("href"), a.textContent]).toEqual(["/projects/k3f7a2qz", "<b>SSO</b>"]);
    expect(h.querySelector(".chip-project")?.textContent).toBe("Project: <b>SSO</b>");
    expect(h.querySelector("b")).toBeNull();
    strip.update(input({ summary: summary() }));
    expect(h.querySelector(".chip-project")).toBeNull();
  });
});
```

- [ ] **Step 2: Run them to verify they fail**

Run: `(cd web && npx vitest run test/view.test.ts test/strip.test.ts)`
Expected: FAIL: no `a.chip-project`, no `.chip-filter`, and a type error on `project` in `summary({...})`.

- [ ] **Step 3: The chip on a room row**

In `web/src/rooms-table.ts`, add a member at the end of `interface RoomRow`:

```ts
  // project is the maku project the room's issue belongs to, when the viewer may see it.
  project?: { id: string; title: string };
```

In `function roomRow`, find the statement that appends the cells (`tr.append(needs, cell("td", a), repo, status, cell("td", c.pr), last, id);`) and replace it with:

```ts
  const task = cell("td", a);
  if (row.project) {
    // A second link in the row: app.css lifts it above the task link's stretched ::after.
    const chip = document.createElement("a");
    chip.className = "chip chip-project";
    chip.href = `/projects/${encodeURIComponent(row.project.id)}`;
    chip.textContent = row.project.title;
    chip.title = "Project";
    task.append(" ", chip);
  }
  tr.append(needs, task, repo, status, cell("td", c.pr), last, id);
```

- [ ] **Step 4: The project filter of the room list**

All in `web/src/view.ts`.

(a) `RoomFilters` gains a member; the interface reads:

```ts
export interface RoomFilters { mine?: boolean; needsMe?: boolean; repo?: string; closed?: boolean; closedCount?: boolean; q?: string; project?: string }
```

(b) In `roomsURL`, right after `if (f.repo) q.set("repo", f.repo);`:

```ts
  if (f.project) q.set("project", f.project);
```

(c) Add `import { icon } from "./icons";` beside the other imports.

(d) In `listRooms`, in the `resolved` object literal (the one that reads `mine`, `needsMe`, `closed` and `repo` from `params`), add a member. `roomId` is the pattern `view.ts` already exports; a project's id has the same shape.

```ts
    project: [filters.project ?? params.get("project") ?? ""].find((id) => roomId.test(id)),
```

(e) Right after the statement that creates the `notice` element and sets its `aria-live` attribute, add:

```ts
  // The project filter comes from a link (a project page, a chip's URL): it shows as a chip that
  // removes it, since the list has no project picker.
  let project = resolved.project;
  const projectChip = document.createElement("span");
  projectChip.className = "chip chip-filter";
  const projectName = document.createElement("span");
  const projectClear = document.createElement("button");
  projectClear.type = "button";
  projectClear.dataset.act = "clear-project";
  projectClear.setAttribute("aria-label", "Remove the project filter");
  projectClear.append(icon("x"));
  projectChip.append("Project: ", projectName, " ", projectClear);
  const showProject = (rows: RoomRow[]) => {
    projectChip.hidden = !project;
    projectName.textContent = rows.find((r) => r.project?.id === project)?.project?.title ?? project ?? "";
  };
  showProject([]);
```

(f) In the call that appends the filters to the toolbar (`tools.append(mine.label, needsMe.label, needTypeFilter, closed.label, repo, search, notice);`), add `projectChip` after `repo`:

```ts
  tools.append(mine.label, needsMe.label, needTypeFilter, closed.label, repo, projectChip, search, notice);
```

(g) In `fill`: add `showProject(rows);` right after `latestRows = rows;`; change the `filtered` line and the `key` line so both count the project (find the `key` line with `grep -n "rowNeedType(r)\])" web/src/view.ts`):

```ts
    const filtered = mine.input.checked || needsMe.input.checked || !!chosenType || !!repo.value || !!project;
    const key = JSON.stringify([filtered, closed.input.checked, chosenType, closedN, query, sort, project, sorted.map((r) => [rowCells(r, now), r.status, rowNeedType(r), r.project])]);
```

(h) In `syncURL`, right after `if (repo.value) p.set("repo", repo.value);`:

```ts
    if (project) p.set("project", project);
```

(i) In `refetch`, the `fetchRooms` call gains the filter; its first argument reads:

```ts
    const rows = await fetchRooms({ mine: mine.input.checked, needsMe: needsMe.input.checked, repo: repoNow || undefined, closed: closed.input.checked,
      closedCount: recount, project }, (m) => { if (mark === seq) notice.textContent = m; });
```

(j) Right after the line `repo.addEventListener("change", () => { syncURL(); void refetch(); });`:

```ts
  projectClear.addEventListener("click", () => {
    project = undefined;
    countFor = "\n"; // no repository filter reads so: the next fetch counts the closed rooms again, without the project
    showProject(latestRows);
    syncURL();
    void refetch();
  });
```

The first fetch needs no edit: it spreads `resolved`, which now carries `project`.

- [ ] **Step 5: The chip on the room page**

In `web/src/summary.ts`, in the `Summary` type's `status`, right after the `repository?: string;` member:

```ts
    project?: { id: string; title: string }; // the maku project the room's issue belongs to, when the viewer may see it
```

In `web/src/strip.ts`, in `chips`, right after the line that pushes the `chip-routine` chip (`if (rLink) links.push(chip("chip-routine", ...`):

```ts
  if (st?.project) {
    links.push(chip("chip-project", label("Project:"), " ", el("a", { href: `/projects/${encodeURIComponent(st.project.id)}`, textContent: st.project.title })));
  }
```

The header's chip links are already styled (`.page-header .chip a`), so the strip needs no CSS.

- [ ] **Step 6: Style the two list chips**

In `web/src/app.css`, right after the rule `.rooms td.room-id { position: relative; z-index: 1; cursor: text; }`:

```css
/* A row's project (rooms-table.ts): a chip that is a link, above the row's stretched link. */
.rooms a.chip-project { display: inline-block; max-width: 24ch; margin-left: 6px; overflow: hidden; text-overflow: ellipsis; vertical-align: bottom; color: var(--link); text-decoration: none; }
.rooms a.chip-project:hover { text-decoration: underline; }
.rooms a.chip-project:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
```

and right after the rule `.list-tools .notice:empty { display: none; }`:

```css
/* The project filter (view.ts): a chip whose button removes it. */
.list-tools .chip-filter { display: inline-flex; align-items: center; gap: 4px; padding-right: 0; color: var(--foreground); }
.list-tools .chip-filter button { min-width: var(--hit); padding: 0; border: 0; border-radius: 999px; background: transparent; color: inherit; display: inline-flex; align-items: center; justify-content: center; }
.list-tools .chip-filter button:hover { box-shadow: none; color: var(--link); }
```

- [ ] **Step 7: Build, then run the type check and the whole web suite**

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass. `web/test/shell.test.ts` still finds `mountShell(app, { section: "rooms", title: "Rooms", get, theme })` in `view.ts`, which this task does not touch.

- [ ] **Step 8: Commit and open pull request 3**

```bash
git add web/src web/test internal/humanapi/ui/dist
git commit -m "feat(web): show a room's project and filter the room list by project"
task check
```

Expected: `task check` exits 0, `ui:test` and `ui:check` included. Then:

```bash
git push -u origin feat/projects-web
gh pr create --title "feat(web): the Projects view: index, project page and chips" --body "$(cat <<'EOF'
## What

Phase 2 of the Projects design, slice 3 of 4.

- A fifth header link, Projects, after Rooms, shown only with the `projects` capability.
- `/projects`: one table (Project, Repositories, Progress, Needs you, Open) with a Closed toggle bound to `?closed=1`, auto-refreshing like the room list.
- `/projects/{id}`: a breadcrumb back to the index, the totals, members grouped by repository with the room's status line or the issue's state, pull requests and cost, the counts of what is not listed, and a note when the data is older than three poll periods.
- A room row and the room page name their project; `/?project=<id>` filters the room list and shows a removable chip.

## Notes for review

Both project tables reuse the rooms table's styles and its stretched row link. Titles from GitHub are set as text. No new font size or colour token.

## Testing

`task check`
EOF
)"
```

---

# Pull request 4: reader pages

```bash
git switch main && git pull --ff-only && git switch -c docs/projects-reader-pages
```

Reader pages state what is, in the present tense. `hack/docs.sh` refuses a design decision id (a capital letter and a number, such as the spec's decision numbers written that way), the words it lists as status vocabulary, a dead relative link or anchor, and a how-to over 1500 words. `hack/vocabulary.sh` refuses the four banned phrases. Neither new page describes `handoff` into a project or the CLI filters: phase 3 documents those when it ships them.

### Task 14: the concept page, the how-to, the glossary and the ledger

**Files:**
- Create: `website/content/docs/concepts/projects.md`, `website/content/docs/use/repositories/projects.md`
- Modify: `website/content/docs/concepts/_index.md`, `website/content/docs/use/repositories/_index.md`, `website/content/docs/concepts/glossary.md`, `website/content/docs/status.md`

**Interfaces:**
- Consumes: the behaviour of pull requests 1 to 3 and of phase 1's poller.
- Produces: the pages `/docs/concepts/projects/` and `/docs/use/repositories/projects/`, which Task 15 and phase 3 link to.

- [ ] **Step 1: Write the concept page**

Create `website/content/docs/concepts/projects.md`:

````markdown
---
title: "Projects"
weight: 65
description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and how it differs from multi-repository coordination."
diataxis: explanation
---

A **maku project** is one GitHub issue, the **umbrella**, and every issue below it in GitHub's
sub-issue tree. GitHub stays the source of truth for the project's name, its members and whether
it is open. Maku mirrors that tree, joins each member to the task that works on it, and shows the
whole feature on one page: what is done, what needs you, which pull requests are open and what it
has cost.

A project groups work. It starts no run, holds no plan and has no budget: a member becomes a task
only when a maintainer puts the trigger label on that member, as for any other issue.

## How a project reaches the page

```mermaid
flowchart LR
  gh["GitHub<br/>umbrella issue and sub-issues"] -->|"polled every minute"| poller["factory<br/>project poller"]
  tasks["Tasks"] -->|"joined by repository and issue"| poller
  poller -->|"writes its status"| project[("Project object")]
  project -->|"read, then filtered for the viewer"| broker["broker :8080"]
  rooms["Rooms"] -->|"status line, what needs you"| broker
  broker -->|"project/v1"| ui["web UI<br/>/projects"]
```

1. A maintainer puts the project label on an issue in a repository the factory serves. The
   label is the factory's `projects.label`; with no label configured the feature is off.
2. The factory's project poller finds the labelled issue, walks its sub-issues and writes a
   `Project` object: the umbrella's title and state, each member's issue, state, tasks and pull
   requests. Nobody edits that object by hand.
3. The broker reads the object, drops what the viewer may not see, and adds what only a live
   room knows: the member's status line and whether it waits on the viewer.
4. The web UI renders the answer on `/projects` and `/projects/<id>`.

Maku never writes to the umbrella. Closing the issue on GitHub closes the project; reopening it
brings the project back.

## Who sees what

A project follows the rule of the room list: what GitHub lets you read is what maku shows you.

| You can read | You see |
|---|---|
| The umbrella's repository and a member's repository | The member, with its room, status, pull requests and cost |
| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost total is withheld, since it would reveal their spend |
| Not the umbrella's repository | No project: it is absent from the index, its page is `404`, and no room names it |

Progress and "needs you" count only the members you see. An admin sees every project in full.
A check that cannot run hides the member or the project rather than showing it.

## Limits

| Limit | Value |
|---|---|
| Open projects per factory | 20; past that the lowest issue numbers win |
| Members per project | 100; the page counts the rest |
| Depth of the sub-issue tree | 8 levels |
| Owners | A sub-issue sits under the same GitHub owner as its parent |
| A closed project | Kept 30 days after its issue closes, then removed |
| Freshness | One poll period, a minute by default; up to 10 minutes for the pull requests GitHub links to a member with no task |

A labelled issue below another umbrella is its own project: it shows as one row in its parent and
keeps its own members. Members in a repository the factory does not serve are counted, not
listed. When GitHub cannot be read, the page keeps the last answer and says how old it is.

## What a project is not

- **Not coordination.** [Multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}})
  plans one change across two repositories, with a versioned plan and confirmations. A project
  holds any number of issues and plans nothing. A coordination family whose issue sits under an
  umbrella shows inside that project.
- **Not a GitHub Project.** GitHub's Projects are boards and tables over issues. A maku project is
  a sub-issue tree with the factory's view of it; the two do not read each other.
- **Not a way in.** The trigger label on an umbrella is refused with a comment that points at its
  sub-issues.

To make one, see [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
````

- [ ] **Step 2: Write the how-to**

Create `website/content/docs/use/repositories/projects.md`:

````markdown
---
title: "Group work in a project"
linkTitle: "Projects"
weight: 60
diataxis: how-to
description: "Make a maku project from a GitHub umbrella issue, add sub-issues, hand each one to the factory, and follow the whole feature on one page."
---

A project shows one feature on one page: every issue under a GitHub umbrella issue, with the task
that works on each. This page makes one. For what a project is and who may see it, read
[Projects]({{< relref "/docs/concepts/projects.md" >}}).

## Before you start

- Your operator turned the feature on: `projects.label` in the factory's configuration and
  `human.projects.enabled` on the broker
  ([configuration]({{< relref "/docs/reference/config.md#broker-fields" >}})). The umbrella chart
  sets both from `global.projects.label`. The examples below use the label `maku/project`.
- You can label issues in a repository the factory serves.
- The web UI shows **Projects** in its header. If it does not, the feature is off.

## 1. Label the umbrella issue

Open or pick the issue that describes the feature, and put the project label on it:

```bash
gh issue edit 412 --repo acme/platform --add-label maku/project
```

Within a minute the project appears on `/projects`, with no member yet. A project can exist
before its first task.

## 2. Add sub-issues

Add each piece of work as a sub-issue of the umbrella, on GitHub
([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).
A sub-issue may sit in another repository of the same owner, and may have sub-issues of its own:
every issue below the umbrella is a member.

Members show as plain rows that link to GitHub until a task works on them.

## 3. Hand each sub-issue to the factory

Membership starts nothing. Put the trigger label on each sub-issue you want worked on, as you
would on any issue:

```bash
gh issue edit 413 --repo acme/platform --add-label factory/ready
```

The member's row now links to its room and shows the room's status line. Do not put the trigger
label on the umbrella itself: the factory removes it and comments that the sub-issues are the way
in.

## 4. Follow the project

Open **Projects**, then the project ([web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}})):

- The header line gives the progress (closed members over the members you see), what needs you,
  and the cost so far.
- Members are grouped by repository. A row opens its room, or the issue on GitHub when it has no
  task.
- A line under the groups counts what is not listed: members you cannot read, members in
  repositories the factory does not serve, and members past the first 100.

In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.

## 5. Close it

Close the umbrella issue on GitHub when the feature is done. The project moves under the
**Closed** toggle of the index and is kept for 30 days. Removing the project label instead
removes the project at once; the issues and their tasks are untouched.

## Project or coordination?

| | Project | [Coordination]({{< relref "/docs/use/repositories/multi-repository.md" >}}) |
|---|---|---|
| Groups | Any number of issues, up to 100, in repositories of one owner | One change in two repositories |
| Made by | A label on an umbrella issue, and GitHub's sub-issues | A coordination plan the factory writes and you confirm |
| Starts runs | Never; each sub-issue is labelled on its own | In the order its plan sets |
| Holds | Progress, what needs you, pull requests, cost | A versioned plan, dependencies, recovery |

Use a project to see a feature; use coordination when two repositories must change together.
A coordination family can sit inside a project.
````

- [ ] **Step 3: Link the two pages from their sections**

In `website/content/docs/concepts/_index.md`, add a card right after the `multi-repository/` card:

```
  {{< card link="projects/" title="Projects" subtitle="A feature as one GitHub umbrella issue: what maku mirrors, who sees what, and the limits." >}}
```

and, in the same file's front matter, extend `description` so it reads `... hardening, multi-repository coordination, projects, and end-to-end stories."`.

In `website/content/docs/use/repositories/_index.md`, add a card right after the `multi-repository/` card:

```
  {{< card link="projects/" title="Group work in a project" subtitle="Label an umbrella issue, add sub-issues, and follow the whole feature on one page." >}}
```

and change the front matter's `description` to:

```yaml
description: "Onboard a repository, make it agent-ready, add opt-in browser verification, enable the OpenCode harness, coordinate across repositories, and group a feature's work in a project."
```

- [ ] **Step 4: The glossary entry and the ledger row**

In `website/content/docs/concepts/glossary.md`, in the factory's table, add a row right after the `| **Split** | ...` row:

```markdown
| **Project** | A GitHub umbrella issue and every issue below it, mirrored as a `Project` object and shown on `/projects` with progress, what needs you, pull requests and cost. It groups tasks and starts none ([Projects]({{< relref "/docs/concepts/projects.md" >}})) |
```

In `website/content/docs/status.md`, find the ledger that opens with `{{< status-ledger title="Rooms, chat, and steering" variant="capabilities" >}}` and add, right before that ledger's closing `{{< /status-ledger >}}` (its last row today is "Animated room rail"), followed by one blank line:

```
{{< status-row title="Projects" state="shipped" tag="opt-in" >}}
Group a feature's tasks under a GitHub umbrella issue: an index and a page per project with progress, what needs you, pull requests and cost, filtered by what each viewer may read on GitHub. Off until `projects.label` is set.
{{< status-refs >}}[Projects]({{< relref "/docs/concepts/projects.md" >}}) · [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}){{< /status-refs >}}
{{< /status-row >}}

```

- [ ] **Step 5: Run the docs gate**

Run: `task docs`
Expected: exit 0. The how-to links to the web UI page with no anchor on purpose: its `#projects` section arrives in Task 15, which then points the link at it.

- [ ] **Step 6: Commit**

```bash
git add website/content/docs
git commit -m "docs(website): explain projects and how to make one"
```

### Task 15: the reference pages and the package map

**Files:**
- Modify: `website/content/docs/reference/api.md`, `website/content/docs/reference/config.md`, `website/content/docs/use/interfaces/web-ui.md`, `AGENTS.md` (`CLAUDE.md` is a symlink to it)

**Interfaces:**
- Consumes: the routes, parameters and fields of Tasks 4, 5, 8 and 9; the pages of Tasks 10 to 13.
- Produces: the anchors `#get-apiprojects` and `#get-apiprojectsid` in `reference/api.md`, and `#projects` in `use/interfaces/web-ui.md`.

The rows of `reference/api.md` are single long lines. Each edit below replaces an exact substring; find it with `grep -n`, and if it does not match, the row changed: read the row and make the same change by meaning.

- [ ] **Step 1: The route table of `:8080`**

In `website/content/docs/reference/api.md`:

(a) In the `| `GET /api/rooms` |` row, replace

```
and the caller's own role. A room whose access cannot be verified
```

with

```
`project` (`{id, title}`: the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, while `human.projects.enabled` is on and the caller may see it; absent otherwise), and the caller's own role. A room whose access cannot be verified
```

(b) In the same row, replace

```
`?needs_me=1`, rows with `needsMe`.
```

with

```
`?needs_me=1`, rows with `needsMe`; `?project=<id>`, the rooms of that project's members the caller may see (a project that is unknown, or that the caller may not see, lists nothing, with no error).
```

(c) In the same row, replace `` `?repo` applies, `mine` and `needs_me` do not `` with `` `?repo` and `?project` apply, `mine` and `needs_me` do not ``, and replace `` under the same `?repo` (only rooms `` with `` under the same `?repo` and `?project` (only rooms ``.

(d) Right after the `| `GET /api/needs` |` row, add two rows:

```markdown
| `GET /api/projects` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read, one [row](#get-apiprojects) each; `?closed=1` adds the closed ones. Registered while `human.projects.enabled` is on; off, `404` |
| `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
```

(e) In the `| `GET /api/install` |` row, replace `"capabilities": {routines, policies, approvalMemory, learning, skills}}` with `"capabilities": {projects, routines, policies, approvalMemory, learning, skills}}`, and replace ``(`Routines`, `Policies`, `Learning`; `` with ``(`Projects`, `Routines`, `Policies`, `Learning`; `projects` is `true` while `human.projects.enabled` is on; ``.

(f) In the fields table of `### `GET /api/rooms/{id}/summary``, the `| `status` |` row ends with `agent-written text the room shows beside its Needs-you card |`. Replace that ending with:

```
agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
```

(g) In the `Param` table of `### `GET /api/needs``, add a row after the `| `repo` |` row:

```markdown
| `project` | One project's: the rooms of its members the caller may see. A project that is unknown, or that the caller may not see, lists nothing |
```

- [ ] **Step 2: The two route sections**

In the same file, insert right before the heading `### `GET /api/needs``:

````markdown
### `GET /api/projects`

The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read: an array of rows,
`[]` when there is none. The open ones, or every one with `?closed=1`. Open projects come first,
then the ones that need the caller most, then by title. A project is listed only when the caller
may read its umbrella's repository, checked as the room list checks a room's; an admin sees all.
Each count covers the members the caller may see. The `X-Rooms-Access` header is the room list's.

| Field | Holds |
|---|---|
| `id` | The project's id, eight characters: the name of its `Project` object, and the `<id>` of `/projects/<id>` and `?project=<id>` |
| `title`, `url` | The umbrella issue's title, bounded, and its page on GitHub |
| `repository`, `issue` | The umbrella: `owner/name` and its number |
| `state` | `open` or `closed`, the umbrella's |
| `repositories` | How many repositories the visible members sit in |
| `progress` | `{done, total}`: the visible members whose issue is closed, over the visible members |
| `needsYou` | How many visible members have a room that waits on the caller |
| `open` | `total` less `done` |

| Status | When |
|---|---|
| `200` | The rows |
| `401` | Not a human's token; a sponsored principal's included |
| `404` | `human.projects.enabled` is off |
| `429` | `rate_limited`: over the caller's read budget (10/s, burst 20, per replica), shared with `GET /api/rooms` |
| `503` | The `Project` objects cannot be read. Retry |

### `GET /api/projects/{id}`

One project as the caller may read it. The broker reads the `Project` object, drops every member
whose repository the caller may not read, and adds the status line and "needs you" of the members
whose room it can read for the caller. The unfiltered object never leaves the broker.

```json
{
  "schema": "project/v1",
  "id": "k3f7a2qz",
  "title": "SSO for tenants",
  "url": "https://github.com/acme/platform/issues/412",
  "repository": "acme/platform",
  "issue": 412,
  "state": "open",
  "observedAt": "2026-12-16T10:02:11Z",
  "progress": {"done": 4, "total": 6},
  "needsYou": 1,
  "costMicroUSD": 8420000,
  "restricted": 0,
  "unserved": 2,
  "truncated": 0,
  "groups": [
    {
      "repository": "acme/platform",
      "members": [
        {
          "issue": 413,
          "title": "OIDC client",
          "url": "https://github.com/acme/platform/issues/413",
          "state": "open",
          "room": "h2k9x4mb",
          "status": {"kind": "waiting-you", "icon": "!", "text": "Waiting for your review"},
          "needsYou": true,
          "pullRequests": [{"repository": "acme/platform", "number": 420, "state": "open", "url": "https://github.com/acme/platform/pull/420"}],
          "costMicroUSD": 2310000
        }
      ]
    }
  ]
}
```

| Field | Holds |
|---|---|
| `schema` | `project/v1` |
| `id`, `title`, `url`, `repository`, `issue`, `state` | As a row of `GET /api/projects` |
| `closedAt?` | When the umbrella closed |
| `observedAt?` | When the factory last read the project on GitHub: the web UI says the data's age past two minutes. Absent before the first read |
| `progress`, `needsYou` | Over the visible members, as on a row |
| `costMicroUSD?` | What the visible members' tasks cost, in millionths of a dollar. Absent while `restricted` is above zero: a total would reveal the hidden members' spend |
| `restricted` | Members the caller may not read. They are in no group |
| `unserved` | Members in repositories this factory does not serve |
| `truncated` | Members past the 100 the factory keeps |
| `groups` | `[{repository, members}]`, the umbrella's repository first, then by name; `[]` when no member is visible |
| `groups[].members[]` | `issue`, `title`, `url`, `state` (`open` or `closed`, the issue's); `room?`, the room of the member's newest task; `status?`, that room's status line as the room list gives it (`{kind, icon, text}`), absent once the room is gone or when it cannot be read; `needsYou`, whether a room of the member waits on the caller; `pullRequests?` (`[{repository, number, state, url}]`, `state` one of `open`, `closed`, `merged`, at most 5); `costMicroUSD`, the member's tasks' cost; `project?`, the id of the member's own project when it is itself an umbrella |

| Status | When |
|---|---|
| `200` | The project |
| `401` | Not a human's token; a sponsored principal's included |
| `404` | `no such project`: no project has this id, or the caller may not read its umbrella's repository. The two are one answer. Also every id while `human.projects.enabled` is off |
| `429` | `rate_limited`: over the caller's read budget, shared with `GET /api/rooms` |
| `503` | `access_unverified`: the check on the umbrella's repository could not run past the cache; or the `Project` object cannot be read. Retry |

````

Before saving, compare the two status tables with the handlers as they merged (`listProjects`, `projectRoute` and `projectFor` in `internal/humanapi/projects.go`): each row is one branch of that code. If a branch differs from a row, the code is right and the row changes.

- [ ] **Step 3: The configuration key and the web UI page**

In `website/content/docs/reference/config.md`, add a row right after the `| `human.needs` |` row:

```markdown
| `human.projects` | `{enabled}`: serve the [Projects view]({{< relref "/docs/concepts/projects.md" >}}): [`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}}), `GET /api/projects/{id}`, the pages `/projects` and `/projects/<id>`, the `project` a room row and a summary name, and `?project=` on the room list and the needs. Off by default: the broker then reads no `Project` object, and the routes are `404`. On, the broker's Role needs `get`, `list` and `watch` on `projects`, which the chart grants. It shows what the factory mirrors, so it is useful only with the factory's `projects.label` set; the umbrella chart sets both from `global.projects.label` |
```

In `website/content/docs/use/interfaces/web-ui.md`:

(a) In `## The room list`, append to the paragraph that starts `Filter buttons refetch from the API`:

```markdown
 A room in a [project]({{< relref "/docs/concepts/projects.md" >}}) shows the project as a chip beside its task; the chip opens the project, and `/?project=<id>` keeps that project's rooms, with a chip that removes the filter.
```

(b) In `## The room page`, in the `- **Title strip and workflow card:**` bullet, replace `PR/issue links, verdict,` with `PR/issue links, the room's project, verdict,`.

(c) Insert a section right before `## Routines`:

```markdown
## Projects

**Projects** appears in the header when the install has the Projects view on ([Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}})). It lists the projects you may read:

1. **Index (`/projects`):** one row per project with `Repositories`, `Progress` (closed members over the members you see), `Needs you` and `Open`. Tick **Closed** to add the projects whose umbrella issue closed in the last 30 days. The list refreshes like the room list.
2. **Project page (`/projects/<id>`):** the header line gives the progress, what needs you and the cost so far. Members are grouped by repository: a row opens the member's room and shows its status line, or links to the issue on GitHub when no task works on it; pull requests carry their state. A member that is itself a project opens that project.
3. **What is not listed:** a line under the groups counts the members you cannot read (the cost total is then withheld), the members in repositories the factory does not serve, and the members past the first 100. When the factory has not refreshed the project for more than two minutes, the page says how old its data is.

A project you may not read is `No such project`, the same as one that does not exist.

```

(d) In the front matter, change `description` to:

```yaml
description: "Watch rooms, follow projects, steer runs, decide approvals, manage upkeep routines, and review lessons and run skills in the Maku web UI."
```

(e) In `website/content/docs/use/repositories/projects.md` (Task 14), point the web UI link at the new section: replace `{{< relref "/docs/use/interfaces/web-ui.md" >}}` with `{{< relref "/docs/use/interfaces/web-ui.md#projects" >}}`.

- [ ] **Step 4: The package map**

Run: `grep -n "internal/factory/project\b\|internal/projectwire\|internal/projectview" AGENTS.md`
Expected: the `internal/projectwire` and `internal/projectview` rows of Task 3, and phase 1's row for `internal/factory/project`. If the last is absent, add it to the factory's table, right after the `internal/factory/taskid` row:

```markdown
| Intake | `internal/factory/project` | the project poller: a labelled umbrella issue and its sub-issue tree mirrored into a `Project`'s status, joined to the Tasks on each member, leader-only, bounded (20 open projects, 100 members, 8 levels) |
```

In the first table, update the `internal/humanapi` row so it names the view: replace `` `:8080` WebSocket, room list, actions, embedded UI; `` with `` `:8080` WebSocket, room list, the Projects view, actions, embedded UI; ``.

- [ ] **Step 5: Run the docs gate, then the whole gate**

Run: `task docs`
Expected: exit 0.

Run: `task check`
Expected: exit 0.

- [ ] **Step 6: Commit and open pull request 4**

```bash
git add website/content/docs AGENTS.md
git commit -m "docs(website): document the Projects routes, config key and pages"
git push -u origin docs/projects-reader-pages
gh pr create --title "docs(projects): reader pages for the Projects view" --body "$(cat <<'EOF'
## What

Phase 2 of the Projects design, slice 4 of 4.

- A concept page (what a project mirrors, who sees what, the limits) and a how-to (label the umbrella, add sub-issues, label each sub-issue for the factory, follow, close).
- Reference: `GET /api/projects`, `GET /api/projects/{id}`, `project` on the room list, the needs and the summary, the `projects` capability, `human.projects`.
- The web UI page, the glossary, the capability ledger and the package map.

## Testing

`task check`
EOF
)"
```

---

## Self-review

**Spec coverage** (phase 2 of `docs/superpowers/specs/2026-12-16-projects-design.md`):

| Spec item | Task |
|---|---|
| `internal/projectwire`: `project/v1`, the index row, the room's ref, Kubernetes-free | 1 |
| `internal/projectview`: the `Source` on an uncached reader, the two sentinels | 2 |
| The pure filter: umbrella gates the project, each member gates on its repository, counts and cost withheld, admins see all | 3 |
| `GET /api/projects`, `?closed=1`, the capability, the two UI routes | 4 |
| `GET /api/projects/{id}`: one `404` for missing and unreadable, `503` when unverified, live status from the room rows | 5 |
| `human.projects.enabled`, off by default, and the broker's wiring | 6 |
| RBAC on `projects`, chart values, schema, render tests, the shared value | 7 |
| `roomRow.project`, `project=` on the room list, open and closed | 8 |
| `project=` on the needs, `status.project` in `summary/v1` | 9 |
| The fifth header link behind its capability, `DESIGN.md` | 10 |
| The index page: one table, the Closed toggle, empty and error states, auto-refresh | 11 |
| The project page: crumbs, totals, groups, links, status or state, pull requests, cost, the three counts, the staleness note, `404` and error | 12 |
| The chip on a room row, the `?project=` filter chip, the chip on the room page, the bundle | 13 |
| The concept page with its diagram, the how-to, the glossary, the ledger | 14 |
| `reference/api.md`, `reference/config.md`, `use/interfaces/web-ui.md`, the package map | 15 |

Left to other phases, by the spec's own cut: the `Project` kind, the poller, the intake refusal and the factory's keys (phase 1); the shell and the rooms table (phase 0); `handoff` into a project, the CLI and MCP filters, the text view's project column and the New task button on the project page (phase 3).

**Placeholder scan.** Every code step carries its code. Three steps ask the worker to look before writing, and say what to do with each answer: Task 2 Step 1 (whether the scheme registers `Project`), Task 7 Step 1 (what phase 1 already threads through the charts), Task 15 Step 4 (whether phase 1 added its package-map row). Task 15 Step 2 asks for the status tables to be compared with the merged handlers, because the tables are documentation of that code.

**Type consistency.**

| Name | Defined | Used |
|---|---|---|
| `projectwire.View`, `Group`, `Member`, `Status`, `PullRequest`, `Row`, `Progress`, `Ref`, `Schema` | Task 1 | Tasks 3, 4, 5, 8, 9; mirrored by `ProjectView`, `ProjectGroup`, `ProjectMember`, `ProjectPullRequest`, `ProjectRow`, `ProjectProgress` in `web/src/projects.ts` (Tasks 11, 12) with the same JSON names |
| `projectview.Source`, `ErrNoProject`, `ErrProjectsUnavailable` | Task 2 | Tasks 4, 5, 6 |
| `projectview.Viewer`, `Live`, `Filter`, `RowOf`, `RefFor` | Task 3 | Tasks 4, 5, 8, 9 |
| `humanapi.Projects` (`List`, `Get`), `Server.Projects` | Task 4 | Tasks 5, 6, 8, 9 |
| `(*Server).projects`, `projectViewer`, `projectLive`, `projectRepos`, `roomFilter.only` | Task 4 | Tasks 5, 8, 9 |
| `(*Server).projectScope`, `roomFilter.project`, `roomFilter.bare`, `roomRow.Project` | Task 8 | Task 9 (`needsScan`); the web's `RoomRow.project` (Task 13) |
| `(*Server).projectRefFor`, `summary.Summary.Status.Project`, `needsFilter.project` | Task 9 | the web's `Summary.status.project` (Task 13) |
| `NavSection` `"projects"`, `InstallCapabilities.projects`, icon `folder` | Task 10 | Tasks 11, 12 (`mountShell({ section: "projects" })`) |
| `usd`, `mountProjects`, `progressWords`, `ProjectRow` | Task 11 | Task 12, `main.ts` |
| `mountProject`, `projectRoute`, `staleWords`, `STALE_MS`, `projectId` | Task 12 | `main.ts` |
| `RoomRow.project`, `RoomFilters.project` | Task 13 | `view.ts`, `rooms-table.ts` |

`closedRows` and `closedCount` change signature in Task 8; their only callers are in `listRooms`, rewritten in the same step. `mountProjects` and `mountProject` take the three parameters the brief fixes (`app`, `get`, `theme`, and `id` second for the page), then optional ones for tests (`refresh`, `now`), so phase 3's calls with the fixed parameters compile unchanged.

**Code blocks and `gofmt`.** Struct tags and comments in this plan's Go blocks may not sit in the columns `gofmt` wants. Every Go step ends with a build or a test; run `gofmt -w` on the files a step touched before its commit, and let `task lint` be the judge.




