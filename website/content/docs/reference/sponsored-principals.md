---
title: "Sponsored principals"
weight: 70
description: "A machine starts factory work only as a sponsored principal: a client-credentials client bound to a maintainer, with a day in dollars, a ceiling on every request and a list of repositories. Internal principals, RunLore's, may carry internal data."
diataxis: reference
---

Off by default: with no `api.sponsored`, `POST /v1/tasks` is `404` and the broker lists no
`run_create`. A machine starts factory work only as a **sponsored principal**: a machine client
at your identity provider that the config binds to a maintainer, with a day in dollars and a ceiling on every request.
Its request becomes a `Task` of `spec.source.kind: api`, which triage, the gate and narration then
treat as any other. Source: `internal/factory/api/tasks.go`.

```mermaid
flowchart LR
  C["sponsored client<br/>client credentials"] -->|"run_create"| B["broker /mcp"]
  B -->|"POST /v1/tasks<br/>same token, Idempotency-Key"| F["factory :8082"]
  F -->|"Task source.kind api<br/>sponsor, maxMicroUSD"| T[("Task + room")]
  T --> R["triage: task at the ceiling,<br/>each run at a third"]
  R --> L[("ledger: system:name's day")]
```

What a sponsored principal may and may not do:

| May | May not |
|---|---|
| Start tasks on its listed repositories through `run_create` on `/mcp`, or `POST /v1/tasks` | Steer, approve, decide, or call `POST /v1/runs` |
| Read rooms of its repositories (a chat principal: public rooms only, unless private repositories are unlocked) | Choose the class, tier, template, auto-merge or egress of its task |
| Speak for a linked chat user, once the factory resolved that user's current GitHub login | Exceed its `maxCostUSD` per request, its `dailyUSD` per day, or `maxOpenTasks` |

`api.sponsored` is a list; each entry holds:

| Key | Holds |
|---|---|
| `name` | A DNS label. The principal is `system:<name>`, the ledger key and `requestedBy`. Never `factory`, `runlore`, `scheduler`, `room-broker`, `policy` or `upkeep`, nor a name in `api.systemPrincipals`; unique |
| `clientIDFile` | The file holding the principal's client id, read at each use (the host's sync rewrites it when ids change). It must name a **machine (client-credentials) client**: every subject of that client becomes `system:<name>`, so a client with human subjects would admit them all as the principal. Unique across entries, and never the web UI's or `maku`'s client |
| `sponsor` | A GitHub login, the maintainer accountable for the principal. It must be in `maintainers` of every repository in `repositories` |
| `repositories` | The listed repositories the principal may use, spelled as listed; at least one |
| `dailyUSD` | The principal's day, in (0, `budgets.factoryDailyUSD`] |
| `maxCostUSD` | The largest `max_cost` one request may ask for, in (0, `dailyUSD`] |
| `maxOpenTasks` | How many of its tasks may be open at once. Default 3. A **soft cap**: it is counted before the Task is created, so a burst of N concurrent distinct requests can open up to cap+N-1 tasks |
| `onBehalfOf.slack` | `{"<team id>/<user id>": <maintainer login>}`: a request naming `chat:slack:<team>/<user>` (or the legacy alias `slack:<team>/<user>`) is sponsored by that maintainer instead. An unknown user is `not_linked`, a login outside `maintainers` is `not_a_maintainer` |
| `onBehalfOf.slackLinks` | `true`: a chat user `onBehalfOf.slack` does not list is looked up in the broker's [self-serve link]({{< relref "/docs/reference/slack.md#self-serve-link" >}}) records (`GET /v1/links/chat` or `GET /v1/links/slack` on `:8443`, as `system:factory`, reading Postgres `chat_links`). The link names an account at your identity provider, never a login: the factory resolves the account's **current** GitHub login through `api.access`, then holds it to `maintainers` (or `MayStart` where `access.start: write`) as any sponsor. No link, an inactive account or no GitHub link is `not_linked`; a lookup that fails is `503 link_unverified`. **The config wins**: a user listed in `onBehalfOf.slack` is never looked up. Needs `api.access`; refused on an internal principal |

**One principal per chat provider, scoped to one workspace.** In `maku-broker`'s `human.chat.providers.<name>`, a sponsored principal may back at most one chat provider and two providers never share a principal. On every `/api/chat/*` route and `/mcp` tool, an `onBehalfOf` (canonical `chat:<provider>:<workspace>/<user>`, or `slack:<team>/<user>` normalized to `chat:slack:<team>/<user>`) or `provider`/`workspace` pair that does not name the calling principal's own configured provider and `workspaceID` is refused `not_permitted` before any read: one adapter's bearer never speaks for another provider or workspace.

**What a chat principal may read (private-repository Lock 3).** While `human.chat.providers.<name>.allowPrivateRepos` is `false` (the default for SaaS providers), every read that principal makes (`task`, `inbox`, `room_tail`, `GET /api/chat/home`) returns a non-public room (`spec.dataClass: internal`) only as a restricted stub (`{room, restricted: true, url}` with no title, repository, summary or log text), and `GET /api/chat/repos` marks private repositories ineligible (`chat_private_repos_disabled`) unless all three private-repository locks hold (`Repository.spec.privateCode.acknowledged`, `human.intake.plan.internal`, and `allowPrivateRepos: true`). On an `events` provider, `run_create` with `on_behalf_of` is refused `proof_required` so filings go through `POST /api/chat/tasks` with a verified Confirm click.

Whenever `api.sponsored` is set, the client's token must carry the install's audience, or the token
is refused: `api.audience` or `api.audienceFile` under `preset: generic`.

**Preset: ZITADEL** ([identity]({{< relref "/docs/install/identity.md#the-presets" >}}))

The audience is the project: `api.projectIDFile` names the file holding the ZITADEL project id, and
it is required whenever `api.sponsored` is set.

`api.sponsored` also needs `meter.prices`: a ceiling in dollars is meaningless on unpriced runs, and
without prices the intake answers `503 meter_unpriced`. The chart mounts the files from
`sponsoredSecret` ([chart](https://github.com/Smana/maku/blob/main/charts/maku-factory/README.md)). Config load checks every row above
and admission checks the sponsor again.

**The request.** `max_cost` is mandatory, in USD: at least $0.01, at most the principal's
`maxCostUSD` and at most the largest `taskUSD` among the tiers (a chat provider's principal may omit
`max_cost` on `run_create` to take the DM ceiling `min(workflowCeiling, principal.maxCostUSD)` from
the factory's catalogue). It is stored as `spec.maxMicroUSD`,
which the CRD makes immutable. Class, tier, template, auto-merge and egress are never the caller's:
unknown fields are refused, and `dataClass` is optional and never read: the task's class is derived
from the repository's GitHub visibility (`internal` for a private or internal repository), and a
visibility the factory has not read is `503 access_unverified`. The sponsor and `onBehalfOf` come from
the config and the link map, never from the caller. [The endpoint]({{< relref "/docs/reference/api.md#post-v1tasks" >}})
lists the refusals.

**The ceiling's split.** Triage caps the task at `min(tier taskUSD, max_cost)` and each run at a
third of `max_cost` (`min(tier runUSD, max_cost / 3)`), the meter holding each run to its own cap.
Tokens follow at the reference rate ($1.70 per million), so a run that cannot be priced keeps a
ceiling too.

**An api task is never split.** The scoper offers no split to a task with a ceiling: its children
would each carry their own and escape it.

**A titled task waits for its issue.** The factory detects a titled api task by its text starting with
`# `, and waits up to 2 minutes for the issue the intake files just after creating the Task. An
untitled text that itself starts with `# ` is mistaken for one and waits the same 2 minutes before
it proceeds. Known; nothing is lost but the wait.

**Who pays.** With `budgets.perPerson.enabled: true`, a chat task carrying a linked human (`onBehalfOf`) reserves atomically under three ledger keys ([Budgets]({{< relref "/docs/reference/budgets.md#per-person-caps" >}})): fleet (`system:factory`), the human (`github:<lowercase-login>` under `budgets.perPerson.dailyUSD`), and `system:<name>` as the outer daily aggregate breaker (always enforced regardless of `budgets.enforcePrincipal`, carried on the run claim as `agents.ogenki.io/charged-sponsor`); retries keep the sponsor key. A machine-only api task (no linked human) or a linked chat task with `budgets.perPerson` off charges `system:<name>` beside the fleet under `dailyUSD`. A maintainer's `/factory retry` moves the payer to the retrier, as for any task: they pay as the retrier, with their own day. With per-person caps off (`budgets.perPerson`), a retried machine api task's runs are charged to the fleet only: nobody's day applies, but the task's ceiling still holds.

**What bounds the day.** The intake checks the principal's day (spent plus reserved, plus the
request's whole `max_cost`) and answers `429 principal_budget_exhausted`, but that check is
**advisory**: nothing is reserved at intake. The hard limit is the run-time reservation under
`system:<name>`, which is enforced whatever `budgets.enforcePrincipal` says, together with each
run's ceiling/3 cap held by the meter. A later run refused for the day escalates the Task
(`budget-person`), possibly with a pull request already open.

**If a principal leaves the config.** Its live runs are no longer held to its day (the day comes
from the declaration), and a task that needs a new run escalates `principal_unknown`. Remove a
principal only once its tasks have ended.

**The issue.** With a `title`, the factory files the issue itself with the factory App (no label: the
Task exists already), the body ending with a footer naming the sponsor and the principal;
`spec.issueAuthor` is the sponsor. Without a `title` the Task has no issue. Text from a machine goes through the hidden-character strip, the draft rules (with a title)
and the redactor, and the Task's `spec.text` is `untrusted`.


## Internal principals

Off by default: `api.internalPrincipals` is empty. An internal principal is a sponsored principal
that may carry **internal** data: RunLore, one known caller, declared beside the others in its own
list, so a sponsored principal never loosens to `internal`. It reuses the sponsored path end to end
(the OIDC authenticator, the `api` source kind, the ceilings, `maxOpenTasks`, the day); what
differs is decided in one place each. Source: `internal/factory/api/internal.go`.

An entry holds a sponsored principal's keys (`name`, `clientIDFile`, `sponsor`, `repositories`,
`dailyUSD`, `maxCostUSD`, `maxOpenTasks`; `onBehalfOf` is **refused**) and:

| Key | Holds |
|---|---|
| `minConfidence` | In (0, 1]: a finding below it is `202 below_threshold` |
| `dailyTasks` | At least 1: tasks of the principal created this UTC day, any kind, so `/intake/runlore`'s tasks count too |
| `verification` | Admits [`POST /v1/tasks/{task}/verification`]({{< relref "/docs/reference/api.md#post-v1taskstaskverification" >}}) for this principal |
| `publishStarts` | Default false. `factory/publish` on the stub of this principal's `api` task also starts the fix, see [`factory/publish`](#internal-principals) |

The name `runlore` is allowed on an internal principal only. Names and client id files are unique
across `api.sponsored`, `api.internalPrincipals` and `api.systemPrincipals`.

Its task is `source.kind: api`, `requestedBy: system:<name>`, `dataClass: internal`, with the
request's `maxCostUSD`. Triage forces `investigate` for any task whose `requestedBy` is an internal
principal, never from the body. The gates run in this order: the request's own checks, the verdict
and `minConfidence` (`202`), the dedup (`200`; a duplicate is answered before the caps, so a replay
never reads as a refusal), `dailyTasks`, `maxOpenTasks`, the day. The dedup key is
`api:<name>:<Idempotency-Key>`; the task name carries a generation, so a key whose task ended starts
a new one. The public issue is the same stub `/intake/runlore` files, from the same code
(`internal/factory/finding`).

```mermaid
sequenceDiagram
  participant R as RunLore
  participant F as factory
  participant M as maintainer
  R->>F: POST /v1/tasks (incident, internal)
  F-->>R: 201 task, stub issue (factory/proposed)
  Note over F: investigate: the triager's proposal stays in the room
  M->>F: label the stub factory/publish
  F->>F: CheckDraft, redact, sanitise as public text, redact, render through GitHub
  F->>F: infer the class from the proposal's ## Files
  F->>M: new issue (no trigger label, class:<c>), status.published recorded
  alt publishStarts
    F->>F: fix task, generation 0, charged to the publisher
  else
    M->>F: label the new issue factory/ready
    F->>F: fix task with spec.origin = the investigate task
  end
```

**`factory/publish`.** The issue poller (leader only) reads it on the stub issue of an `investigate`
task. Only the last label event's actor counts, through the same maintainer and write checks as
`factory/ready`; anyone else's is answered `unauthorised_labeller` and removed. The proposal is the
last handoff to `implementer` that the task's triager run recorded itself. Its first line is the
title and the rest the body, held to the issue template, scanned by the redactor as written, then
made inert (every link, bare URL, address, @mention and issue or commit reference becomes a code
span, no HTML survives, no hidden character), scanned again, then rendered through GitHub's `POST /markdown` with the repository as context: any anchor or
mention, issue or commit link in the page refuses it, title and body alike. The footer naming the
maintainer is added after this gate, and is the one deliberate mention.
A refusal (`task_not_ended`, `no_proposal`, `invalid_draft`, `redacted`, `live_reference`) is a
comment on the stub and the label removed, so a retry is a new label; nothing is created. A render
that fails, a rate limit included, is no refusal: as when the write check gets no answer, nothing is
filed or said, the error is logged and the label waits for the next poll.

Making text inert has two independent checks, because no parser here is GitHub's. A last scan that
does not use goldmark trusts only a backtick span on one line and a fence opening and closing at
column 0. If it finds a form anywhere else the text is withheld (`live_reference`), as it is for an
unclosed column-0 fence, which would swallow the footer. Indented code and nested fences move to a
column-0 fence first, which ends a surrounding list or quote there, so their content is kept. What
is still refused when it holds a link or a reference: an inline code span over several lines, a
code span with a pipe in a document that has a table, a table cell beyond its header's columns,
and an ordered list numbered like a commit.

The factory files the issue **once per task**, with no trigger label (only a marker,
`factory/published-from:<task>`, which grants nothing and lets a retry after a crash find the issue
instead of filing a second): the maintainer reads it on GitHub and starts it with `factory/ready`, which is the second, money
spending decision. With `publishStarts` on the principal, `factory/publish` is that decision too (see below).

**`## Files` and the inferred class.** The triager's brief asks for a fourth section, `## Files`: each
repository path the change touches, one `` - `path` `` per line, at most 10. The factory reads that
section from the proposal (it ends at the next `## ` heading or the footer's `---` line). A line of any other form, a path with a `..`
segment, a leading `/`, a path over 200 bytes, or more than 10 lines, empties the list. `filefence.Infer` then names the class: among the
classes that declare `allowedFiles` and are neither `review`, `revert`, adopted nor oracle-backed, the one whose `allowedFiles` admit
every path and whose `protectedFiles` admit none. None, several, or no path: `review`. The filed issue carries the label
`class:<c>` and `status.published.class` records it; a retry re-reads the filed body and adds the label if it is missing. The fix task
of the published issue (`spec.origin` set) takes it as `spec.predictedClass`, and triage keeps it when the repository declares that
class and it is not `revert`; a `class:` label a maintainer applies to the issue still takes precedence. Otherwise the class is `review`.

**With `publishStarts`.** For an `api` task of an internal principal that declares it, the same label also starts the fix, as
`factory/ready` would: generation 0, `spec.origin` the investigate task, `spec.predictedClass` the inferred class, `requestedBy`
the publisher, who is charged. The start skips intake's advisory day check, so the reservation at queueing binds (see
[security]({{< relref "/docs/reference/security-controls.md#internal-principals-and-publishing" >}})). Nothing starts when any Task exists on the issue, when the
issue is closed, when it was edited since it was filed, or when its text is withheld: the issue stays filed and `factory/ready`
remains the way to start it. The invariant is one Task and one charge per issue: when `factory/ready` and a publish retry land in the
same poll, the publish start wins (generation 0, charged to the publisher), and `factory/ready` is answered `task_active` on a later
poll. A closed issue starts nothing. The comment on the stub says the fix started, which task and class, and who pays.

**`spec.origin`.** The poller sets it on a new `factory/ready` task only when a task of the same
repository carries the label `agents.ogenki.io/published-issue: <n>` **and** its
`status.published.issue` is that issue. It is fixed at creation and never read from issue text, so
nothing a person or an agent writes can forge one. Every webhook event of the fix's room repeats it
(`origin`, [API]({{< relref "/docs/reference/api.md#webhooks" >}})); it rides the task facts, so the broker needs no new state.
