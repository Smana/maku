# Projects: design

**Status:** decided with the owner (grilling session, 2026-12-16); not built.
**Scope:** `api/factory/v1alpha1` (a new `Project` kind), a new `internal/factory/project`
package, `internal/factory/config`, `internal/factory/forge`, `internal/factory/intake` (one
refusal), `internal/factory/taskid`, `internal/factory/fmetrics`, new `internal/projectwire` and
`internal/projectview` packages, `internal/humanapi`, `internal/summary`, `internal/config` (the
broker's), `internal/maku` + `internal/app` (CLI), `web/`, both charts, and the reader pages.
**Not here:** everything listed under [Left out](#left-out).

**Sources:** a four-part fact-finding pass at `2f82a2a1` (backend model, web UI, prior specs,
GitHub's sub-issues API) summarised under [Evidence](#evidence), and Amp's Projects, Spaces and
Workspaces documentation as the external reference.

## Goal

**One feature that spans several repositories has one name and one page in maku.** A person can
answer "what is left on this feature, what waits on me, which pull requests carry it and what has
it cost?" without adding rooms up by hand.

A Project only groups and reports. It never orders, gates, budgets, plans or starts work.

## Evidence

What maku has today, read at `2f82a2a1`:

| Fact | Where |
|---|---|
| A Task, a Room and an AgentRun each carry exactly one `owner/name` | `api/factory/v1alpha1/task_types.go:102-104`, `api/v1alpha1/room_types.go:69-73`, `api/v1alpha1/agentrun_types.go:54` |
| A factory serves a flat list of at most 8 repositories | `internal/factory/config/config.go:411-413` |
| The only cross-repository grouping is the coordination parent: exactly 2 children, one per repository, public only, off by default, execution refused | `api/factory/v1alpha1/coordination_types.go:52-86`, `internal/factory/coordination/validate.go:115-137` |
| Splits, `dependsOn` and the 1 to 5 handoff slices are single-repository | `internal/factory/reconciler/split.go:437`, `internal/intake/plan.go:55-57`, `internal/humanapi/handoff.go:62-91` |
| A handoff's group identity is not kept: `handoff_starts` lives 7 days and has no query by handoff | `internal/store/handoffs.go:81-113` |
| The room list is one flat table; every filter takes one repository | `web/src/view.ts:500-563`, `internal/humanapi/rooms.go:480-525`, `internal/app/maku.go:406-422` |
| The factory deletes a Room when its task ends; the closed view covers 30 days and 200 rooms | `internal/factory/reconciler/roomclose.go:146`, `internal/humanapi/closedlist.go:22-25` |
| A room is readable when its repository is readable on GitHub; admins see every room | `internal/humanapi/access.go:44-73` |
| The web UI is vanilla TypeScript with no router; the header is built four ways and `listRooms` is one 370-line closure | `web/src/main.ts:28-44`, `web/src/view.ts:316-688`, `.impeccable/critique/2026-12-01T10-50-09Z__web-src.md` |
| The splitter already calls GitHub's sub-issues API, same repository only | `internal/factory/forge/github.go:695` |
| No project, epic or workspace concept exists, and GitHub Projects v2 is not integrated | whole-tree search |

GitHub's sub-issues, from its documentation:

- `Issues: read` covers reading a parent and listing sub-issues; `Issues: write` covers adding one.
- The plain issue JSON carries `parent_issue_url` and `sub_issues_summary`.
- A parent holds at most 100 sub-issues, nested at most 8 levels; an issue has one parent.
- Sub-issues may sit in another repository. The REST reference says "the same repository owner";
  the 2025-09-11 changelog says cross-organisation is supported. The two disagree.
- GitHub Enterprise Server has sub-issues from 3.18.
- A GitHub App cannot read user-owned Projects v2, which is why this design does not use them.

How Amp cuts the same ground: a *Project* is an environment and repository set (one primary, up to
20 more), a *Space* is a coordinating agent that spawns threads, a *Workspace* is the team. Maku
already has the first as the factory itself and a bounded form of the second as coordination. The
missing piece is a passive, named grouping, which is what this design adds.

## Decisions

Numbered as asked in the session.

1. **A Project is one GitHub issue, the umbrella.** GitHub is the source of truth for its name,
   description, discussion, membership and open or closed state. Maku mirrors it.
2. **A label makes an issue a project.** A maintainer puts the configured label on an issue in a
   served repository. Nothing becomes a project by accident, and a project can exist before its
   first task.
3. **Members are every descendant** in GitHub's sub-issue tree. A task spawned from a member
   (split part, review, fix, coordination child) belongs to the same project. When labelled
   umbrellas are nested, the nearest one above an issue wins; a project never contains another
   project's members.
4. **The page shows the whole feature in served repositories.** A member with a maku task links
   to its room; a member without one is a plain row linking to GitHub. Members in repositories
   this factory does not serve appear only as a count.
5. **The factory writes a `Project` resource** that mirrors the umbrella. Nobody edits it by hand
   and Flux does not write it, as with `Task` and `Room`.
6. **Humans create the umbrella on GitHub; handoff attaches.** `handoff` gains one optional
   argument, the project, and files its issues as sub-issues of the umbrella. One handoff still
   targets one repository: a three-repository feature is three handoffs into one project.
7. **A Project is separate from coordination.** Coordination keeps its plan and limits. A
   coordination family whose parent issue sits under an umbrella shows inside that project.
8. **The umbrella's repository gates the project; each row gates on its own repository.** A
   member the viewer cannot read collapses into a count, and the cost total is withheld.
   Admins see everything, as they do for rooms.
9. **A fifth header link, Projects,** shown only when the feature is on, opens an index; each
   project has a page. A Rooms row shows its project as a chip.
10. **Refactor only what projects touch.** The Rooms list is split into data, filters and a
    reusable table, and one shared page shell with a breadcrumb serves Rooms and the two project
    pages. Routines, Policies, Learning, System and the room page keep their headers. The
    phase 0 plan cuts narrower than this: it extracts the table and the shell, and leaves data
    fetching and the filters inside `listRooms`, since the project pages need neither.
11. **A project follows its issue and is kept 30 days after it closes.** Maku never closes the
    umbrella; it shows that every member is done. Reopening the issue brings the project back.
12. **Totals: progress, needs-you, pull requests and spend.** Read-only. No project budget.
13. **CLI and MCP get filters, not new tools.** No Slack in this version.
14. **A trigger label on an umbrella is refused with a pointer.** Membership never starts a run:
    the trigger label on each sub-issue stays the only way in.
15. **One factory-wide key, `projects.label`, off when unset.**
16. **One spec, phased, one plan per phase** ([Phases](#phases)). The session cut three phases;
    the read-only one proved too large for one plan and is split in two here, the object and its
    poller first, the view second.

## Design

```mermaid
flowchart LR
  gh[("GitHub<br/>umbrella issue + sub-issues")]
  subgraph factory[maku-factory]
    poller["project poller<br/>internal/factory/project"]
    tasks[("Task objects")]
  end
  cr[("Project object<br/>status = the mirror")]
  subgraph broker[maku-broker]
    view["projectview<br/>per-viewer filter"]
    api["/api/projects<br/>/api/rooms?project="]
  end
  ui["web: /projects<br/>CLI, MCP"]
  gh -->|"labelled issues, sub-issue tree"| poller
  tasks -->|"task, cost, pull request"| poller
  poller -->|"writes status"| cr
  cr --> view --> api --> ui
```

### The Project resource

`Project`, group `maku.ogenki.io/v1alpha1`, namespaced in the factory's namespace, defined in
`api/factory/v1alpha1/project_types.go`. Its CRD ships in `charts/agent-factory-crds` with the
other factory kinds; `charts/maku-factory` carries the RBAC.

- **Name:** `taskid.Name(taskid.ProjectKey(repository, issue))`, where the key is
  `github:project:<owner/name>#<n>`. It is the project's id in every URL and argument.
- **Spec** (immutable): `repository` (`owner/name`) and `issue`.
- **Status:**

| Field | Meaning |
|---|---|
| `title`, `url` | the umbrella's |
| `state` | `open` or `closed` |
| `closedAt` | when the umbrella closed; drives the 30-day retention |
| `observedAt` | the last successful sync |
| `members[]` | at most 100, see below |
| `unserved` | members in repositories this factory does not serve |
| `truncated` | members beyond the 100 kept |
| `conditions[]` | `Synced`, with a closed reason code: `synced`, `github_unavailable`, `repository_unserved`, `over_limit` |

- **A member:** `repository`, `issue`, `title`, `url`, `state` (`open`, `closed`), `stateReason`,
  `project` (the id of a nested project when this member is itself an umbrella), `tasks[]` (at
  most 8, newest first: `name`, `costMicroUSD`, `ended`) and `pullRequests[]` (at most 5:
  `repository`, `number`, `state` of `open`, `closed` or `merged`, `url`).
- The newest entry of `tasks[]` is the member's room, since a room's id is its task's name. A
  member's cost is the sum of its tasks' costs. A task's cost is copied from
  `status.usage.costMicroUSD` on every pass and never lowered, so it outlives the Task and its
  Room.
- A review task counts under the member whose pull request it reviews, and a fix task under the
  member whose issue it fixes; neither is a row of its own.
- **Linking lives in the Project's status only.** Tasks and Rooms get no new field or label, so
  intake, the task reconciler and the Room controller are untouched.

Bounds, as constants: 20 open projects per factory, 100 members per project, 8 levels. Beyond 20
open projects the first 20 by repository name then issue number are mirrored; the rest are
counted on a metric and logged once a pass, and one already stored keeps its last mirror with
`Synced=False`, reason `over_limit`.

### The project poller

`internal/factory/project`, leader-only, on its own period `poll.projects` (default 60 s). It
does nothing when `projects.label` is unset.

1. **Discover.** For each served repository the fence gives to this factory, list open issues
   carrying `projects.label`. This reuses the cached, conditional `Labeled` call the trigger
   label already uses, so an unchanged poll costs no rate limit.
2. **Create or revive.** A labelled open issue with no `Project` gets one; a `closed` Project
   whose umbrella is open and labelled again goes back to `open`.
3. **Retire.** A Project whose umbrella left the list is read once: closed means
   `state: closed` and `closedAt`; label removed means the object is deleted at once. A closed
   Project is deleted 30 days after `closedAt`.
4. **Walk the tree.** Breadth-first from the umbrella through GitHub's sub-issues, with
   conditional requests per node. The walk stops at a labelled issue (a nested project, kept as
   one row), at 8 levels and at 100 members.
5. **Join tasks.** Match each member to the Tasks on its `(repository, issue)`. Add as members
   the issues of coordination children whose parent Task is a member.
6. **Pull requests.** For a member with a task, the pull request comes from the Task's status.
   For an open member without one, GitHub's linked pull requests are read when the member
   changed and at least every 10 minutes, at most 60 reads a pass; a closed member keeps what
   was last read.
7. **Write** the status when the mirror differs, or when `observedAt` is one and a half periods
   old. An unchanged project is therefore rewritten every second pass, not every pass.

A failed GitHub read keeps the last status and sets `Synced=False`; the page then says how old
its data is from `observedAt`.

Metrics, created as `agent_factory_*` and served as `maku_factory_*`: `projects` (a gauge by
`state`) and `project_sync_total` (a counter by `result`: `ok`, `error`, `truncated`, `refused`).
No per-project label.

### The refusal at intake

When the trigger label lands on an issue that carries `projects.label`, intake removes the
trigger label and comments once, through its existing refusal path, with a new reason code
`project_umbrella`: the comment says to label the sub-issues or hand off into the project.

### The broker

- **`internal/projectwire`**, Kubernetes-free: the JSON the web UI, the CLI and MCP share.
- **`internal/projectview`**: a `Source` that reads `Project` objects with an uncached reader, and
  a pure `Filter` that applies decision 8. The unfiltered view never leaves the broker.
- **Filter rule.** The viewer needs read on the umbrella's repository, else the project does not
  exist for them (404 on its page, no chip, absent from the index, and `project=` answers an
  empty list as an unreadable `repo=` does). A sponsored principal sees no project. Each member needs read on its own
  repository, else it is counted in `restricted`. Progress and needs-you are computed over the
  members the viewer sees. `costMicroUSD` is omitted when `restricted` is above zero. A missing
  GitHub login, a false answer and an error all restrict, as coordination does.
- **Routes:**

| Route | Answer |
|---|---|
| `GET /api/projects?closed=1` | the index rows the viewer may see |
| `GET /api/projects/{id}` | `project/v1` |
| `GET /api/rooms?project={id}` | the rooms of the project's visible members |
| `GET /api/needs?project={id}` | the needs of those rooms |

- `roomRow` gains `project: {id, title}` and `summary/v1` gains `status.project`, both only
  when the viewer may see the project.
- `/api/install` gains the capability `projects`, on when the broker's `human.projects.enabled`
  is true. The `maku` chart sets it from the same value that sets the factory's `projects.label`.

`project/v1`:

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
  "unserved": 1,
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
          "status": {"kind": "reviewing", "icon": "review", "text": "Reviewing"},
          "needsYou": false,
          "pullRequests": [
            {"repository": "acme/platform", "number": 420, "state": "open",
             "url": "https://github.com/acme/platform/pull/420"}
          ],
          "costMicroUSD": 2310000
        }
      ]
    }
  ]
}
```

An index row carries `id`, `title`, `url`, `repository`, `issue`, `state`, `repositories` (how
many the visible members span), `progress`, `needsYou` and `open` (visible open members).

### The web UI

No framework, no client router and no sidebar: the pages stay server-routed.

| Piece | File | Change |
|---|---|---|
| Shared shell: header, primary nav, breadcrumb | new `web/src/shell.ts` | used by Rooms and the project pages |
| Reusable rooms table | new `web/src/rooms-table.ts` | extracted from `listRooms`, no behaviour change |
| Rooms list | `web/src/view.ts` | keeps data, filters and URL sync; a project chip per row; a `project` filter |
| Projects index and page | new `web/src/projects.ts` | `/projects`, `/projects/{id}` |
| Primary nav | `web/src/settingslink.ts` | `NavSection` gains `projects`; the link sits after Rooms and hides without the capability |
| Routes | `web/src/main.ts`, `internal/humanapi/server.go` | the two paths |
| Room page | `web/src/strip.ts` | a project chip in the header metadata, linking to the project |
| Design system | `web/DESIGN.md` | the navigation section names five links |

The index is one table: Project, Repositories, Progress, Needs you, Open, with a Closed toggle.
The project page groups members by repository; each row shows the issue, its title, the room's
status or the issue's state, its pull requests and its cost. Below the groups, one line gives the
members the viewer cannot see, those outside this factory and those truncated. When the data is
older than three poll periods the page says so: an unchanged project's `observedAt` moves every
second pass.

### Handoff, CLI and MCP (phase 3)

- **`handoff({project, ...})`.** `project` is an id, `owner/name#N` or the umbrella's URL. It is
  resolved before anything is filed. Refusals, each a closed code:

| Code | When |
|---|---|
| `project_unknown` | no such project, or one the caller cannot see; the two are indistinguishable |
| `project_closed` | the umbrella is closed |
| `project_read_only` | the caller sees the project but cannot write the umbrella's repository |
| `project_other_owner` | the plan's repository has another owner than the umbrella's |
| `project_unavailable` | the Project list cannot be read, or the caller carries no token of their own |

- **Who may file into a project.** Seeing a project needs read on the umbrella's repository;
  adding to it needs write there and on the member's repository. GitHub asks for triage on the
  parent to add a sub-issue, and maku never acts for a person beyond what GitHub lets them do.
- **The issue is filed as today, by whoever files it today** (the person's `gh`, or the broker's
  App). The factory then adds the sub-issue link through one route of its own,
  `POST /v1/projects/{project}/members`, after re-reading the `Project` object and checking the
  caller again. It files nothing on that route.
- **A link that fails leaves the issue filed.** Each filed issue's existing result gains `link`:
  `linked` or `project_link_failed`, so the caller can link it by hand. A repeated link reads as
  failed, since GitHub refuses an issue that already has a parent.
- **Web.** The project page has a New task button that opens the existing form with the project
  prefilled (`/?new=1&into=<id>`; `project=` stays the room list's filter). The form gains no
  project picker.
- **CLI.** `maku projects [--closed]` lists them; `maku rooms --project`, `maku needs --project`
  and `maku start --project` take any of the three spellings; `maku status` names the room's
  project.
- **MCP.** `rooms_list`, `inbox` and `handoff` take `project`. No tool is added to what a model
  sees: `handoff_link`, like `handoff_check`, is unlisted and only the relay calls it.
- **No migration.** The stored handoff's arguments are a JSON document, which gains `project`.

### Configuration

| Key | Where | Default |
|---|---|---|
| `projects.label` | factory config and `Factory.spec` | unset: the feature is off |
| `poll.projects` | factory config | `60s` |
| `human.projects.enabled` | broker config | `false` |
| `global.projects.label` | the `agent-factory` umbrella chart | unset; sets both keys above |

The broker's ServiceAccount gains `get`, `list` and `watch` on `projects`; the factory's gains the
full set on `projects` and `projects/status`.

## Phases

| Phase | Ships | Usable alone | Plan |
|---|---|---|---|
| 0 | A live probe of GitHub's unknowns, recorded in this spec; the Rooms list refactor and the shared shell, with no behaviour change | Yes: same UI, cleaner code | [phase 0](../plans/2026-12-16-projects-phase0-plan.md) |
| 1 | The `Project` kind, the poller, the intake refusal, the config keys, the metrics, the factory chart | Yes: `kubectl get projects` mirrors GitHub | [phase 1](../plans/2026-12-16-projects-phase1-plan.md) |
| 2 | The broker's view and routes, the two web pages, the chips, the reader pages | Yes: a read-only Projects view | [phase 2](../plans/2026-12-16-projects-phase2-plan.md) |
| 3 | `handoff`'s project argument, the New task button, the CLI and MCP filters | Yes: filing into a project | [phase 3](../plans/2026-12-16-projects-phase3-plan.md) |

The phase 0 probe answers, against a real installation:

1. Can a sub-issue have another owner than its parent?
2. Which repositories must an installation token cover to add a cross-repository sub-issue?
3. Which changes move the ETag of a sub-issues list: a child closing, a grandchild closing, a
   pull request being linked?
4. Which GraphQL fields an installation token can read for sub-issues and linked pull requests,
   and what one tree query costs.
5. Whether GitHub Enterprise Server 3.18 needs a preview header.

Until the probe says otherwise, the documented limit is that an umbrella and its members share
one GitHub owner, and phases 1 to 3 are written against that limit.

## Risks

- **Direction.** The finish-line batch argues for subtraction and both competitor reports say to
  refuse coordinators. A Project is a grouping, not an orchestrator, and it ships off by default;
  it is still new surface, and it should be dropped if the owner does not use it weekly.
- **Rate limit.** The poller shares the factory's GitHub budget with intake. Conditional requests
  keep an unchanged project free; the bounds cap the worst case at 20 projects of 100 members.
- **Staleness.** The page lags GitHub by up to one poll period, and linked pull requests of
  room-less members by up to 10 minutes.
- **Naming.** "Project" also names GitHub Projects and the identity provider's project id shown
  in the CLI setup steps. Reader pages say "a maku project" where the two could be confused.
- **Membership is anyone's with triage rights.** Linking a sub-issue adds a row and its cost to a
  project. It grants nothing and starts nothing; it can only mislead a total.
- **Not executed.** The plans' code was written against the tree at `2f82a2a1` and has not been
  compiled or run, apart from a compile-only check of phase 1's Go. The phase 0 probe has not
  called GitHub.

## Left out

- Ordering, gating or budgets across members; cross-repository planning by maku.
- Nested projects, a member in two projects, a project across factories.
- Slack, GitHub Projects v2, GitLab.
- A sidebar, a client-side router, moving the other pages onto the shared shell.
- Closing the umbrella automatically; editing a project from maku.
- A durable repository set like Amp's Project, until the 8-repository or one-team-per-install
  limits move.
