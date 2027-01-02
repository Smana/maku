---
title: "Web UI reference and settings"
weight: 140
description: "Standing permissions, Repositories (/policies), System (/system), Workflows (/workflows), Projects (/projects), Plans (/plans/<id>), and Routines (/routines) routes, theme modes, room forks, UI component specifications and refusal codes for the Web UI."
diataxis: reference
---

Standing permissions, **Repositories** (`/policies`), **System** (`/system`), **Workflows** (`/workflows`), **Projects** (`/projects`), **Plans** (`/plans/<id>`), and **Routines** (`/routines`) routes, theme modes, room forks, UI component specifications and refusal codes for the [Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}).

## Contents

- [What each standing may do](#what-each-standing-may-do)
- [Repositories and System](#settings)
- [The Workflows page](#workflows-page)
- [Routines](#routines)
- [Skills tab](#skills-tab)
- [Suggestions tab and header bell](#suggestions-tab)
- [Theme](#theme)
- [Forks](#forks)
- [Install banner unsafe codes](#install-banner-unsafe-codes)
- [Room page components](#room-page-components)
- [Approval card and rule classes](#approval-card-and-rule-classes)
- [Action refusal reasons](#action-refusal-reasons)

## What each standing may do

A standing is cumulative: watcher, then collaborator, then owner. The **approver** flag adds
deciding on top of any of them. The **driver** is whoever holds the driver token, whatever their role.
`agents-admin` is owner and approver everywhere. The broker checks every action; a hidden
button is a courtesy. Source: `internal/policy/policy.go`.

| Action | Watcher | Collaborator | Owner | Approver flag | Driver |
|---|---|---|---|---|---|
| Read the room, live | yes | yes | yes | | yes |
| Team comment (human-only, never sent to agents) | yes | yes | yes | | yes |
| Fork | yes | yes | yes | | yes |
| Chat (a legacy room message) | | yes | yes | | yes |
| Queue a message for the next run | | yes | yes | | yes |
| Remove a queued message | | yes, your own | yes, your own | | yes, any |
| Steer the running agent via `Now (next step)` (web only) | | yes (under `system:` driver, or queues for human driver) | yes (under `system:` driver, or queues for human driver) | | yes |
| Interrupt (web only) | | | | | yes |
| Promote a queued message to a steer (web only) | | | | | yes |
| Hand a task to a role (start a run) | | | yes | | yes |
| Request the driver token (web only) | | yes, if not the holder | yes, if not the holder | | |
| Give the driver token (web only) | | | | | yes |
| Take the driver token (web only) | | | yes | | |
| Decide an approval (web only) | | | yes | yes | |
| Invite, change roles, close | | | yes | | |

Reading the table:

- **Web only** means a token issued to `maku` is refused, because a local agent could run `maku`. Team comments (`maku comment`), queue, fork and start a run work from either client; MCP exposes no team-comment write tool.
- **Guide agent bar:** visible only to collaborators and owners on open rooms (hidden for watchers and sealed rooms). While a run is live under a `system:` driver or the viewer, a two-mode toggle switches between **Now (next step)** (default) and **Next run**, behind one **Send** button. While another human holds the driver token, **Now (next step)** is replaced by an inline notice naming the holder and sending queues the note for them. When no run is live, only **Next run** is active (no disabled radio).
- **Team tab:** writable by any repository reader (watchers included) on open rooms. Comments are stored as `team_comment` events, strictly excluded from agent `room_read` and run briefs, and never trigger four-eyes. Collaborators and owners see **Use as agent note** on each comment to pre-fill and focus the **Guide agent** bar without sending automatically.
- **A sealed room** accepts no action. Only its owner or an admin may fork it.
- **An agent run** can read and post in its own room and never decides an approval; only the broker's policy engine can decide on a system's behalf.

## Repositories and System {#settings}

Every page header carries the primary navigation (`Rooms`, `Projects`, `Routines`, `Repositories`,
driven by a single `GET /api/install` capability probe), the always-visible **System** gear link
(`/system`), the **Recommendations** bell (shown whenever the caller has tips or repeating-problem lines and `human.recommendations` is on), and the theme toggle. With `policyManagement.stage: manage` (the default), `human.approvalMemory`, or `skills`
on, **Repositories** opens `/policies` (jumping directly to `/policies/approval-memory` only when approval memory alone is on);
off, those routes return `404`. `/system` is always served regardless of policy configuration. Legacy
`/settings`, `/settings/merge-policies*`, `/settings/evidence`, `/settings/approval-memory`, and `/learning`
bookmarks redirect client-side to `/system` and `/policies*`.

| Page | Shows |
|---|---|
| `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Workflows** (with a factory: the way to [the Workflows page](#workflows-page)), **Accounts** (who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack`) and, when `human.recommendations` is on, **Recommendations** switches (toggling the post-task question and the start-form tip via `PUT /api/advice/switches`) |
| `/workflows` | What each workflow runs, stage by stage, which settings are yours, how it has done, and where a failed task goes next ([The Workflows page](#workflows-page)) |
| `/policies` | One row per repository, the one whose policy is closest to going live first and any that cannot be read last: live and shadow policies, pull requests merged on their own and after approval over 30 days, and the next step of the closest policy. Reports are read four at a time and each row fills in alone (`…` until then). A row opens to its policies: mode, agreed decisions with a bar (`4 of 20`), wrong calls, rollback drill and next step; policies with nothing counted fold under **No evidence yet (N)**. A refused binding shows as a word on the row and in full inside it. The policy catalog below links each reusable policy by what it allows and how many repositories use it |
| `/policies/<owner>/<name>` | A repository's five tabs — **Policies** (default), **Decisions** (`?tab=decisions`), **Edit** (`?tab=edit`), **Skills** (`?tab=skills`), and **Suggestions** (`?tab=suggestions`). On **Policies**: one line when the repository is **Connected and valid**, else a chip per problem in words, a refused binding's field and fix, and the hardening readiness with who can see more. **Repository and merge settings** folds what serves it. Then a row per policy, the closest to going live first: what it merges in plain words, mode, progress, next step. It opens to the rest: raw patterns behind **Show raw file patterns**, statistics under **How sure is this?**, what blocks its promotion, each command with **Copy**. `#class-<policy>` opens one. Folds below say once what holds for every policy: the modes, **Workflows (N)**, **Protected paths (N)**, the factory's guardrails, how confidence is calculated ([light](/images/web-ui/policy-repository-1280-light.png), [dark](/images/web-ui/policy-repository-1280-dark.png)) |
| `/policies/<owner>/<name>?tab=decisions` | The recent decisions, read when the tab opens, one row per pull request and ten at a time: its latest outcome (the others folded, with a link to everything recorded), policy (linked to its card), deciding criterion with measured files and lines (plus **Create approval rule** on human-held decisions), and age; and a field to open one pull request's timeline |
| `/policies/<owner>/<name>?tab=edit` | First, what saving does here: YAML to commit under central authority, nothing where the repository's file holds the bindings. The editor uses an **Off / Shadow / Live** radio group (Off writes `disabled`), opens essential fields, and folds valid optional fields into **Shape and checks** and **Expert**. **Backtest the last 30 days** links each changed or unknown pull request with before and after. `#binding-<policy>` opens one binding |
| `/policies/<owner>/<name>/decisions/<pr>` | The pull request's decision timeline, with **Create approval rule** links for human-held decisions |
| `/policies/policies/<name>` | One reusable policy in plain words, the repositories using it, and an editor starting from shipped presets. Each preset offers **Show the YAML**. Essential fields stay open; valid shape, check and expert fields fold. A repository selector runs the same backtest as the bindings editor. This route is matched before `<owner>/<name>` |
| `/policies/evidence` | Leads to `/policies`, its query kept |
| `/policies/approval-memory` | Saved approval grants under the **Approval memory** tab (shown when `human.approvalMemory` is enabled), searchable by text and status, exportable as YAML, with prefilled rule creation from `?repository=&class=&pr=` ([light](/images/web-ui/approval-memory-1280-light.png), [dark](/images/web-ui/approval-memory-1280-dark.png)) |

The repository page is readable at 390 px without horizontal scrolling: decision and backtest tables
become labelled rows. Example captures: [desktop, light](/images/web-ui/merge-policies-1280-light.png),
[phone, light](/images/web-ui/merge-policies-390-light.png),
[desktop, dark](/images/web-ui/merge-policies-1280-dark.png), and
[phone, dark](/images/web-ui/merge-policies-390-dark.png).

| Who | May |
|---|---|
| A reader of the repository | Read everything above |
| A maintainer (write on GitHub), under `central` authority | **Check** bindings and backtest edits: each binding resolved or refused, the `repository-<name>.yaml` manifest to copy and commit, and the pull requests whose decisions change. **Promote to live** an eligible shadow class. Ask an operator for an exception below the minimum, with a justification |
| A maintainer, under `repository` authority | **Promote to live** an eligible shadow class: with `gitops`, the factory opens the one-line pull request and the page links it; without, it shows the proposal and `gh pr create` command. A maintainer still merges. Records close from served live or an unmerged close, with no Merged or Abandon buttons. Ask an operator for an exception below the minimum, with a justification. A not-migrated page keeps the exception requests: they are the broker's records |
| An operator (`policyManagement.operators`) | Approve or refuse a requested exception, once |

**Workflows** on a repository's page lists the workflows a task of this repository may run, the
default first. Each one says what it is for, what one task may spend (`up to $5.10`), its stages in
order, and where a failed task goes next (`If it fails, moves to careful once, up to $13.60`). A task
whose workflow you picked asks before it moves. A stage says what it does here: how many parts the
planner may split a task into, whether a plan waits for your approval, code search, the judge before
the review, and how many rounds it may send the work back. A workflow with no `template` says that
triage chooses its stages. The list comes from the factory's
[catalogue]({{< relref "/docs/reference/api.md#get-v1catalogueownername" >}}), and is left out when the
factory did not answer. It writes nothing: pinning a workflow is not a setting.

The broker checks each of these on every request; a hidden button is only a convenience.

The index's search matches, case-insensitive, every word typed against the repository, the Repository
object and the policy names, beside **All**, **Eligible**, **Shadow** and **Live**. With four policies or
more, a repository's page has a search over their names and modes. Both show how many match
("3 of 9 repositories") and offer **Clear** when none does. The choices are kept in the address (`?q=`,
`?status=`), so a filtered page can be shared; `/` focuses the field, except while you type in another
one, and Escape clears it.

### The Workflows page {#workflows-page}

`/workflows` shows every workflow, one under the other: `quick`, `standard` and `careful`, then your own. It opens
from **System**, from **Workflows** on a repository's page and from the workflow's name in a room. Anyone signed in
who can read one repository may open it. It needs a factory (`factoryURL`), and it changes nothing: workflows live in
your platform's config ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})).

{{< themed-img light="/images/web-ui/workflows-1280-light.png" dark="/images/web-ui/workflows-1280-dark.png" width="1280" height="1450" alt="The Workflows page: quick, standard, careful and thorough workflows with numbered stage flow cards, custom settings badges, dollar ceilings and step-up links." >}}

| On a row | Means |
|---|---|
| **Default in acme/api**, or in several repositories | They run it when nothing names another workflow. Only the repositories you can read are counted and named |
| `up to $5.10` | The most one task may spend. A repository can lower it (`workflow.budget`) |
| A stage | Its model, its effort when one is set, and what it does: `splits into up to 4 parts`, `with code search`, `2 rounds`. Stages render left-to-right in **numbered execution order** (`1`, `2`, `3`, …) connected by `→` arrows, wrapping cleanly on longer workflows and narrow screens |
| A dashed stage | It runs only where a repository asks for it (`workflow.testFirst`) |
| `yours` | Your platform's config sets it. The rest comes with Maku |
| An arrow, or a sentence | Where a task goes when it fails. With neither, a person takes it |

Click a stage to open its settings under the row, each with where it comes from. The address keeps the last one you
opened (`/workflows?workflow=careful&stage=reviewer`).

| Comes from | Means |
|---|---|
| `yours` | Your platform's config |
| `shipped` | Maku |
| `follows the budget` | Nothing names a model: the workflow's budget gives its size |
| `the agent's own` | Nothing sets an effort: the coding agent uses its own |

Under the stages, a line says how the workflow has done: `57 of 93 merged (61%), 36 more moved on to careful. Typical
cost $0.63, typical time 41 min.` It covers the repositories you can read, so two people may see different numbers.

| In the line | Means |
|---|---|
| `57 of 93 merged` | 93 tasks ended in this workflow after at least one run, and 57 of them merged. The 93 include the tasks that somebody stopped. A split is one task. A review or a report has nothing to merge, and is left out |
| `36 more moved on to careful` | They failed here and went on to the next workflow. They count there, not here |
| `Typical cost`, `typical time` | The median of the merged tasks, from ten on: all that one cost, and the time from its first run to its merge. Both include what a task did in another workflow before it moved on to this one, so `careful` by itself costs less |
| `Before`, then `Since your change` or `Since an upgrade` | The workflow's own settings changed: in your platform's config, or with a release of Maku. The date is the first run on the new settings. Another model for a budget (`tiers`) is not such a change, and neither is a new model behind the same name |
| `Too few tasks to compare` | Fewer than 20 tasks, or fewer than 80 on one side of a change, where even 20 points of difference can be chance. The line then has no percentage |
| `It gets the harder tasks` | More than half of its tasks had failed in another workflow first |

The [public record]({{< relref "/docs/concepts/record.md#by-workflow" >}}) counts a task in the workflow it **started**
in, so its numbers differ.

### Try a change to a workflow {#try-a-change}

In an open stage of [the Workflows page](#workflows-page), give a setting another value. Model and judge dropdowns
display **human-readable model labels** (`alias — description`, e.g. `tier-light — light tier (fastest)`). The page says
what that does to the cost of a task, and writes the workflow's entry. **Nothing is saved**: your changes last until you
leave or reload the page. To keep them, press **Copy careful** (the entry starts at `workflows:`; merge it into your
platform's config at its top level, which is `spec` in a `Factory` object, in place of any `careful` there) or **Copy
agent prompt**.

| You see | Means |
|---|---|
| `About $0.12 less per task, if it uses as many tokens as in your last 20 tasks` | The same tokens at the new model's price. The tasks are the last ones that ended in this workflow, in the repositories you can read: two people may see different amounts |
| `Maku can't estimate this` | Past tokens don't tell: another effort or judge, more rounds or a split use other ones. Another model has an estimate |
| `It has no price for tier-light` | Add the name to [`meter.prices`]({{< relref "/docs/reference/budgets.md" >}}), as you would a served model. Maku knows the price of a name by itself once a task's implementer has run on it |
| `Maku can't estimate this now` | GitHub did not say whether you can read one of the repositories. An estimate without its tasks would mislead: change the setting again in a moment |
| `No finished task shows how many tokens this stage uses` | The stage has not run yet in this workflow, or only before Maku kept its tokens |
| The entry | All your settings of this workflow, of its other stages too. The factory has loaded it as it loads its config. What it leaves out [comes from Maku]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}). A workflow of your own is written whole |
| `Your platform's config would refuse this` | The reason is under the setting, or under this line, in the words the factory would use at its start |
| **Copy `<workflow>`** | Copies the resulting `workflows:` YAML entry for your platform's config |
| **Copy agent prompt** | Copies a ready-to-paste prompt asking a coding agent to apply the tried change to your platform's config |
| **Reset** | Clears your unsaved edits in this stage back to the values currently served by your factory |
| **Back to shipped** | The entry without your settings of this stage |

The implementer's model and effort have no list: its model comes from the workflow's budget (`tiers`), which other
workflows share. `maku workflow dry-run careful --file definition.yaml` tries a definition with another budget.

### A policy's page, in words

A policy's page opens with the sentence the factory builds about it: what it merges without you,
what checks the meaning of a change, and what is left open (see
[holds, agreed, signal-checked]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})). The page prints
that sentence and never builds one: a factory that sends none gets "This factory does not say what
checks this policy's meaning". Then one line, **Meaning checked by**, with the way to add a signal
when nothing checks it; the fields the form does not edit (`requires`, `evidence` where no shape or
oracle allows `low`, `monitor`, `oracle`, `author`, `proof`), read-only in plain words; and, under
**Repositories using it**, each binding the reader can see, read-only, linked to the repository's
page where it is edited.

Every field of the editor carries one help line:

| Field | Help line |
|---|---|
| Files it may change | A pull request that touches any other file waits for a maintainer (`file_not_allowed`) |
| Files it must never touch | One matching file sends the whole pull request to a maintainer (`file_protected`) |
| Most files changed, most lines changed | Above this, the pull request waits for a maintainer (`patch_too_large`). Lines are additions plus deletions |
| Most merges a day | After this many, the next one waits until tomorrow (`auto_merge_cap`) |
| Edit files only | A file added, deleted or renamed sends the pull request to a maintainer (`file_added_or_deleted`) |
| Required diff shape | Every changed line must have this shape, or the policy does not apply (`class_mismatch`). A shape is what lets Maku check the meaning |
| Rendered proof (`proof`) | The repository renders its manifests before and after the change, and only what this allows may differ (`proof_fields`, `proof_unseen`). The policy's form shows it read-only: change it in the YAML. A binding's form sets the job and the workflow file |
| Checks that must pass | Each must report success from GitHub Actions on this exact commit. Skipped counts as failed (`holdout_red`). A check says something still works, not that the change is right |
| Changes that need approval | A matching file asks a maintainer even when the policy is live (`approval_required`) |
| Required stages (`requires`) | Tasks touching these files run these stages. A plan and tests together are what let Maku check the meaning of a configuration change |
| Evidence | How many decisions a maintainer must agree with before promotion: 5 when a shape or an oracle checks the meaning, else 20 |
| After a merge (`monitor`) | What Maku watches after a merge, and for how long. Silence here is quiet, not right |
| Detector (`oracle`) | A scheduled workflow names the defects. The pull request must fix exactly those (`oracle_unrequested`, `oracle_finding_open`) |
| Author (`author`) | Whose pull requests this policy takes: the factory's agents, or another bot's by login and branch |

### A guided new policy

**Guide me: what kind of change?**, above the shipped presets of a policy's editor, asks three
questions and writes nothing: it ends in the editor, pre-filled, where **Check the change** returns
the factory's sentence and the backtest is.

1. **What kind of change?** A closed list, below.
2. **What can check its meaning?** The suggested signal for that kind and what it takes.
3. **Where, and how much?** Files, the most files and lines, the most merges a day, each with its
   help line. **Open in the editor** starts from the served policy of the preset's name, or from
   the template when the factory serves none.

| Kind of change | Suggested signal | Preset | Says |
|---|---|---|---|
| Link targets in docs | `links-only` shape | `docs-links` | Can go live after 5 agreed decisions |
| Dead links a scan finds | Oracle and `links-only` | `dead-links` | Needs a detector workflow in the repository |
| Dependency patch updates | `semver-patch` shape | `deps-patch` | Checks the bump, not the release |
| Dependency minor updates | `semver-minor` shape, and a rendered proof once live | `deps-minor` | Stays in shadow until the policy has a rendered proof |
| Prose | None | `docs` | Can go live after 20 agreed decisions |
| Entries a bot adds | None: `added-entry` bounds the structure | `kb-entries` | As prose: 20 agreed decisions before it can go live |
| Configuration (alerts, values, manifests) | Test contract: `requires: [plan, tests]` | `alert-rules` | Needs a test runner for this file type in the repository |
| Generated or formatted files | Equivalence proof | none | Available when proofs ship |
| Application code | none | none | No policy covers it. A maintainer merges |

A card whose promotion is blocked keeps **Promote to live** visible and disabled, with one line per
blocker and its next step: decisions still needed since the last wrong call, the rollback drill to run.

## Routines

The `/routines` surface manages upkeep routines ([Upkeep routines]({{< relref "/docs/concepts/factory.md#upkeep-routines" >}})) for repositories the signed-in caller can read on GitHub. Static routes `/routines/catalog` and `/routines/<owner>/<name>/<routine>/edit` are matched before `/routines/<owner>/<name>/<routine>`.

| Route | Shows |
|---|---|
| `/routines` | Table of bound routines across readable repositories (`?repo=owner/name` filters to one repository): mode (`propose`, `draft`, `pr`, `disabled`), operational/breaker status (`ok`, `half_open`, `paused`), 14-day sparkline (`merged`, `closed`, `no-op`, `escalated`, `empty`), last check with what came of it, next scheduled check, and maintainer controls (**Run now**, **Pause**, **Resume**). Links to `/routines/catalog`, each routine's detail page, and `/edit` |
| `/routines/catalog` | List of every served `Routine` with description, mode and probe; opened in place, a row adds its workflow, what it requires, where its limits, egress and breaker differ from the defaults, its prompt and the repositories bound to it. A repository selector gives each row **Enable**, **Configure** or, without write access, **View** |
| `/routines/<owner>/<name>/<routine>` | Detail & Run History: full `Routine` parameters, `defaultPrompt`, `Prompt SHA` (12-char prefix, full SHA on hover), **Run history** (up to 50 recent `Task` rows with phase, outcome, PR/room links, cost, prompt source/SHA, and `prompt changed` marker when the SHA changed from the prior run), and **Checks that started nothing** (`open_cap`, `upkeep_budget`, `breaker_paused`, `probe_empty`, `probe_refused`, `prompt_invalid`, `cooldown`, `paused_manual`, `kill_switch`, `not_owned`, `disabled`) |
| `/routines/<owner>/<name>/<routine>/edit` | Routine editor (see below) |

### Routine editor (`/routines/<owner>/<name>/<routine>/edit`)

1. **Schedule:** presets or a 5-field UTC cron line, with **Next 3 checks** in local time and UTC.
2. **Mode:** `propose`, `draft`, `pr` or `disabled`.
3. **What it reads:** a parameter the probe cannot do without (`probeWorkflow`, `oracleClass`, `probeAuthor`) that the `Routine` leaves unset. One it sets is never repeated.
4. **Limits:** `maxCostUSD` (with `upkeepDailyUSD` beside it) and `maxOpenPRs`. Values widening the `Routine` are refused (`OverRoutine`).
5. **Instructions:** `.github/maku/upkeep/<routine>.md`, with a **Create on GitHub** or **Edit on GitHub** link and live validation: UTF-8, `<= 4096` bytes, `<= 5` `## ` sections, a `## Verify` section with at least one `- ` or `* ` check item, and no control or invisible (`Cf`) characters.
6. **Advanced:** one fold, open when a value in it differs from what the `Routine` gives: `paused`, `repoPrompt`, `cooldown`, `workflow`, `dataClass`, `skill`, `maxFindings`, optional probe parameters, egress intersected with the repository's `checks.egress`, and yield-breaker overrides. A field left empty inherits.
7. **Check and show the YAML** calls `POST /api/routines/{owner}/{name}/preview` and renders `repository-<name>.yaml` (`Repository.spec.routines[]`) to copy or download. With `routines.uiWrite: true`, **Save** calls `PUT /api/routines/{owner}/{name}/{routine}` to persist into ConfigMap `agent-factory-routine-bindings`; a binding declared in `Repository.spec.routines[]` has no **Save**, and the route returns `409 defined_twice` (`DefinedTwice`). Use `maku config export --routines` to export UI-stored bindings back to GitOps manifests.

| Who | May |
|---|---|
| Repository reader on GitHub | View `/routines`, `/routines/catalog`, and `/routines/<owner>/<name>/<routine>` |
| Maintainer with `write` on GitHub | Trigger **Run now**, **Pause**, **Resume**, validate/export YAML via **Check and show the YAML**, and (when `routines.uiWrite: true` and not GitOps-defined) **Save** |

Example captures: overview ([light](/images/web-ui/routines-overview-1280-light.png), [dark](/images/web-ui/routines-overview-1280-dark.png)), a routine's page ([light](/images/web-ui/routine-detail-1280-light.png), [dark](/images/web-ui/routine-detail-1280-dark.png)), catalog ([light](/images/web-ui/routines-catalog-1280-light.png), [dark](/images/web-ui/routines-catalog-1280-dark.png)), and configurator ([light](/images/web-ui/routines-configurator-1280-light.png), [dark](/images/web-ui/routines-configurator-1280-dark.png)).

## Skills tab {#skills-tab}

On `/policies/<owner>/<name>`, the **Skills** tab (`?tab=skills`) serves run skills for repositories the signed-in caller can read on GitHub (or any served repository for the local operator under `human.mode: local`). When policies are off and `skills` is on, `/policies` lists served repositories from `GET /api/handoffs/repositories` linking straight to `?tab=skills`. Legacy `/learning?repo=<owner>/<name>...` routes redirect to `/policies/<owner>/<name>?tab=skills[&skill=...]` (or `/policies`).

| Tab / route | Shows |
|---|---|
| **Skills** (`/policies/<owner>/<name>?tab=skills`) | The default-branch skills list (`<repo> · <short sha>`). Each skill row displays its state pill (`Offered`, `Not offered` with refusal reason, or `Stopped` with actor/time/reason), offered/loaded/last-load counts, file count and `SKILL.md` size, `Never loaded` badge, optional 30-day outcome line (counts only, no score or cost), optional `Imported from <repo> at <sha>` provenance, and maintainer **Stop** (inline form requiring a reason up to 500 bytes, redacted) / **Resume** buttons. Stopped names removed from the default branch stay listed so maintainers can resume them |
| **Skill detail** (`/policies/<owner>/<name>?tab=skills&skill=<name>`) | Breadcrumb back to **All skills**, status card (state, offered/loaded/last-load counts, 30-day outcome line, **Stop** or **Resume**, and **Edit on GitHub** / **History on GitHub** links), rendered `SKILL.md` instructions (front matter split into a fact panel; HTML disabled, safe web links only), supporting files with byte sizes, **Runs that loaded it** (up to 50 room links), and **Stops and resumes** audit history |

## Suggestions tab and header bell {#suggestions-tab}

The **Suggestions** tab (`/policies/<owner>/<name>?tab=suggestions`) is there when recommendations or skills are on. Each section is read when the tab opens, and shown in this order; a section with nothing to say is not shown, and one that cannot be read says so with a **Retry**. What each suggestion is for: [Suggestions for the whole repository]({{< relref "/docs/use/recommendations.md#repository-suggestions" >}}).

| Section | Read from | Controls |
|---|---|---|
| **Problems that repeat** | `GET /api/advice/fixes?repository=` | **Send to maintainers** (the people whose tasks are counted); **Dismiss** (a maintainer among them). A sent one links to GitHub; a merged one adds the counts before and after |
| **Setup checks** | `GET /api/advice/readiness?repository=` | **Dismiss** (maintainers), one for the whole list |
| **Skills** | `GET /api/skills/recommendations?repo=` | Below |
| **Upkeep routines** | `GET /api/routines/suggestions?repository=` | **Set it up**, **Not now** (maintainers who can set it up) |

The **Skills** section shows cards computed by deterministic rules (`A recurring CI failure`, `From a trusted source`, `Not loaded in 60 days`, `Runs with it do worse`) plus any cards stored by a **Find more** pass in the last 30 days. Every card links its underlying evidence (`Task <room>`, check name, the trusted skill's folder, skill detail link, or 60-day outcome line).

| Control | Who sees it | Behaviour |
|---|---|---|
| **Find more** | Maintainers, when `human.skillRecommendations` is configured | Calls `POST /api/skills/recommendations/find-more` for one bounded model pass over the repository's last 90 days of public summaries; disabled with the next eligible time during the 1-hour per-repository cooldown |
| **Start a task to write it** / **Import it with a pull request** / **Draft removal pull request** | Maintainers, when the card carries a draft | Files the drafted issue via `/api/handoffs` so a task (or the `skill: import` or `skill: remove` handler) opens the pull request; under local sign-in or non-maintainer writer standing, opens a pre-filled GitHub new-issue form instead |
| **Copy prompt** | Any reader | Copies a prompt for authoring the skill locally; falls back to a selected read-only textarea if clipboard access is unavailable |
| **Dismiss** | Maintainers | Calls `POST /api/skills/recommendations/dismiss`; hides the card from everyone on the repository for 90 days |

### Header bell {#header-bell}

When `human.recommendations` is on and `GET /api/advice` returns at least one item for the signed-in caller, the header shows a **Recommendations** bell beside the **System** gear link (with an unread dot while any item is unseen; opening the panel calls `POST /api/advice/seen`). The panel holds:

- **Problems that repeat** — up to three lines for repositories where three or more tasks hit the same pain in the last 30 days with the caller's own task among them, each linking to `/policies/<owner>/<name>?tab=suggestions` with a personal **Hide** button (90 days via `POST /api/advice/tips`).
- **Open** and **History** tips — personal tips grouped by repository (visible only to the caller), with **Keep** / **Hide** actions and the two personal recommendation switches (**ask after a bad task**, **show a tip at start**, synced with `/system` via `PUT /api/advice/switches`).

## Theme

Every page has a theme button, in the room page's dock and in the header elsewhere. Each press
moves it to the next of three modes:

| Button | Theme |
|---|---|
| `theme: light` | Day: light surfaces |
| `theme: dark` | Night: deep navy surfaces |
| `theme: system` | Day or Night as the OS prefers, following it when it changes; the mode until you choose |

The choice is kept in the browser (`localStorage`), so it holds across rooms and reloads. Both
themes are the Ogenki design system's. In each, every text pair and every boundary you must see
(an input, a state border, the focus ring, a status icon) meets WCAG AA; the hairline between
surfaces is decorative. A status is always a word as well as a colour. The design reference is
[`web/DESIGN.md`](https://github.com/Smana/maku/blob/main/web/DESIGN.md).

## Forks

Pick **fork here** on a message or handoff to branch the room at that point.

| Question | Answer |
|---|---|
| What is copied | Events 1 to the chosen one, with their `seq`, then a marker naming the source. The source's data class, repository and retention. The messages still queued at that point, queued again in the fork |
| What is not | The source's members: the fork has none |
| Who owns it | You: owner and driver |
| Approvals | A source owner or admin keeps the source's approval settings; anyone else gets, class by class, the stricter of the source's and a fresh room's |
| A first run | Optional: pick a role (and a PR for a reviewer, egress allow-lists for a non-`internal` room). It starts on a new branch from the latest agent commit at or before the chosen event, on your token and budget. If the run fails, the fork stays made and the panel says why |
| Limits | A prefix over 5,000 events or 32 MiB is refused (`too_large`): fork from an earlier message. Three forks at once, then one a minute |
| Sealed source | Only its owner or an admin |

## Install banner unsafe codes

When the install runs with an unsafe setting, a banner (`role="alert"`) sits above the room list
and every Policies and System page for as long as the setting stays. It names each one and ends with "Use this
install for demos only.":

| Code (`GET /api/install`) | Chart setting | The banner says |
|---|---|---|
| `unsafe_allow_runc` | `sandbox.unsafeAllowRunc` | Runs are not sandboxed |
| `network_policy_none` | `networkPolicies.mode: none` | Nothing confines a run's network |
| `shared_git_token` | `runController.gitSecret` (demo only) | Every role shares one write token |
| `model_key_in_sandbox` | `runController.model.mode: secret` (demo-only, `demoValues`) | The model provider's key sits in every run's sandbox |

The chart computes the list into the broker's `install.unsafe`; the demo shows `unsafe_allow_runc`,
`network_policy_none` and `model_key_in_sandbox`. A room page keeps its own per-run `Not sandboxed`
banner.

### Room list rows

A room is in one group, the first that fits:

| Group | Holds |
|---|---|
| Needs you | Rooms with something only you, or one of a few, can do: a question, a plan, a review, an approval, a retry |
| Running | `running`, `queued` |
| Waiting | `waiting`, `waiting-other`, `waiting-pr`, no status, and any status kind the page does not know |
| Finished | `done`, `finished`, `failed`, `stopped` |

A row has two lines:

| Line | Shows |
|---|---|
| First | The task's issue number and title, or `Room <id>` for a room with no task. The room id is in its tooltip |
| Second | The room page's status line (the API's `status`; the task's phase, else the room's, on hover), the repository, the pull request (a link when the broker sends `prURL`), how long ago the room's log last moved, its project and who started it |
| End of the row | In **Needs you** only: a link named after the act, to the card in the room |

### Sorting and searching the room list

**Options › Sort** orders the loaded rows inside each group (no refetch): latest activity (the default),
oldest activity, newest issue, newest pull request, repository, or most severe status. Rows without
the value come last. The choice is kept in the browser's local storage. In the default order, rooms that
need you go question, plan, review, blocked, then failed.

Ties fall to the issue number, then the room id: fields a refresh does not change, so the order holds across the auto-refresh.

The filters are in the address, so a reload, Back and a shared link keep them: `closed=1`, `mine=1`, `needs_me=1`, `need=<question|plan|review|blocked|failed>`, `following=1`, `repo=`, `project=`, `q=`.

The **Search** box filters the loaded rows after a short pause in typing, on the closed view too. `#579` or `579` matches that issue or PR number exactly; other text matches the title, repository or room id, ignoring case. **Esc** clears it. When nothing matches, the list says `No rooms match "<query>"`.

## Room page components

The room page leads with what is happening now, then the path that led there, then the full
record. From the top:

![Room page components. Transcript, Narrative or Activity · Follow · N new below; Rail (Runs | Team), Path · Evidence · Run setup · Links · Team chat; Breadcrumb and title, project › owner/repo › #N; Now band, state · what the agent does now · Next · budget · merge mode · Needs you · Stop; Needs you cards, (only when something waits); Raw events (fold); and 1 more](/images/diagrams/docs-reference-web-ui-settings-room-page-components.svg)

{{< themed-img light="/images/web-ui/room-run-view-light.png" dark="/images/web-ui/room-run-view-dark.png" width="1280" height="800" alt="A merged room narrowed to its implementer run: the All runs button above the run's own steps, and its node selected on the rail." >}}

| Part | Shows |
|---|---|
| Breadcrumb and title | `project › owner/repo › #N`, each a link where the room has one, then the task's title on one line (`Room <id>` without a task). Above 640 px they sit beside the primary navigation |
| Now band | The loudest block on the page, tinted in the room's state colour. **State and Now**: the status line (`Running — implementer, 13 min`), then what the agent is doing now (its latest sentence, its running call, the call's status and age), a button that jumps to that row; a run with no event for a while adds `quiet for N min`, and the page's motion (the status dot's ring, the live tail) stops. **Next**: what the room waits on and who acts, then `Why: …`, only for what no Needs-you card holds. With no run on, Next leads and the last activity follows as `Last: … · 12 d ago`. **Facts**: one budget meter (dollars and tokens, each `used of limit`; amber from 80 %, red at 100 %, then "stops when spent"), the merge mode as a badge (`live`, `shadow`, `unarmed`, `gate off`) with who merges in words, `Needs you · N`, `View only` for a watcher who cannot act, and the room's **Stop** (asks twice). In a sealed room, `Closed <when> by <who>` takes Next's place. At 640 px and below, each line clamps at two |
| Needs you | Shown only when something waits. One card per pending approval, decided right there (below); then unread `@mentions` in **Team** (**Open Team** switches to the Team tab and marks mentions read), pull requests waiting for your merge (`Approve:` rather than `Merge:` under `merge.approveToMerge`), issues whose author must answer the scoper, and tasks held on your room. A card whose action happens on GitHub ends in a link there and one line naming it (`Merging happens on GitHub.`, `Answer it on GitHub.` …). A viewer who may not decide reads the cards under `Waiting for an approver` |
| Transcript | The conversation, read one of two ways, picked at its top and remembered per browser: **Narrative** (the default: the agents' prose, people's agent-directed messages, handoffs, verdicts and failures, each step folded to one line such as `Ran 3 commands · 1 rejected · 15 s`; a failed step opens itself) or **Activity** (every step open, every row shown). `team_comment` events are skipped here and routed exclusively to the **Team** rail tab. Consecutive messages of one actor in one run share a head. **Follow** keeps the view at the latest row while a run is on; scrolling up turns it off, and new rows are counted on a `N new below` chip that jumps back down. A message longer than about twelve lines shows its start with `Show more`. Each message and handoff can open a fork |
| Rail | Right of the transcript (a labelled strip that opens a drawer below 1100 px), with accessible **Runs** and **Team** (`Team (N)`) tabs. **Runs** holds: **Path** (one node per run with its persona, state or verdict, age, cost and model, planned steps, and the merge badge; hovering/focusing opens its detail card, clicking narrows the room to `#run=<id>` with an `All runs` bar), **Evidence** (verdict, sandbox checks and screenshots), **Run setup** (closed while a run is on; Workflow card, Merge policy, run id/model/effort, data class, driver, and loaded skills) and **Links** (issue, PR, routine and [`human.dashboards`]({{< relref "/docs/reference/config.md#broker-fields" >}})). **Team** holds isolated human-only `team_comment` messages (never sent to agents): shows an unread dot when a live comment arrives while **Runs** is active, calls `POST /api/rooms/{id}/mentions/read` when opened (or on `#team`), displays `Local only — private repository` on non-public rooms, highlights `@login` mentions safely as text spans, offers a **Watcher+** composer with lazy `@` participant autocomplete (`GET /api/rooms/{id}/participants`), and shows **Use as agent note** on each comment for **Collaborator+** on open rooms to pre-fill and focus **Guide agent** without auto-sending |
| Raw events | A fold, closed by default, with every event as the broker wrote it, as current as the transcript |
| Controls | Named groups, each shown only to the standings that use it: **Run** (start a run as a role; a PR URL for a reviewer, egress allow-lists under `advanced`), **Driver** (who holds the token; give, interrupt, request, take with a reason), **Queued for the next run** (edit or withdraw a note; `steer now` for the driver), and **Room**, a fold for owners (members, invite by `@github-login` or `human:<sub>`, close) |
| Dock | Pinned at the foot: the **Guide agent** bar (hidden for watchers and on sealed rooms), the page's notices, and the connection. Its visible label reads **Guide the agent** while a run is live and **Add instruction for next run** while idle. One primary **Send** button pairs with a two-mode segmented toggle: **Now (next step)** (default while a run is live; sends `steer_now` under a `system:` driver up to 1 KiB and 10 per run, or `steering` when the viewer drives, and shows the four-eyes notice) and **Next run** (`queued`, up to 16 KiB, never a reviewer's). When another human holds the driver token, **Now (next step)** is replaced by an inline cue naming the holder and **Send** queues the note for them via `steer_now`. When no run is live, only **Next run** is active. One act at a time: `Sending…` until the broker answers. A receipt line reports what became of a steer. Both a coding agent's [steer link draft]({{< relref "/docs/reference/cli.md#steer-link-drafts" >}}) (`?steer=<draft>`) and Team's **Use as agent note** pre-fill and focus **Guide agent** without auto-sending. The draft is kept per room for the tab's life |

### Keyboard {#keyboard}

Single keys, never with Ctrl, Meta or Alt, and never while you type in a field:

| Key | Does |
|---|---|
| `n` | Jump to now: the Now band's latest activity |
| `f` | Follow the transcript's tail, or stop following |
| `e` | Switch the transcript between Narrative and Activity |
| `[` / `]` | Previous or next run on the rail's path |
| `/` | Write a message |
| `?` | Show the shortcuts (also the **Shortcuts ?** button) |

The first three Tab stops are skip links: **Skip to main content**, **Skip to the transcript** and
**Skip to the message box**.

Destructive acts ask first: **interrupt**, **take**, **steer now** (in the queue), **Stop** and **close room** turn into
`confirm: …` beside a cancel, and go back after 10 s, on cancel, or when the control is hidden. **Request driver token** asks
the same way when the factory (a `system:` principal) holds the token, since the factory hands it over at once:
`confirm: take the token now`, with what follows (**Now (next step)** first, while a run is on, since it moves no token; its next run waits until you give the token back; the token returns to it
after 2 min disconnected or 15 min without an act). A request to a person is sent at once; they decide.

The summary behind the strip, the panel and the notes refetches at most once a second, and only
when an event it folds arrives (a task phase, a limit, progress, a verdict, an approval), not on
every chat line or tool call. A sealed room shows who closed it, has no waiting line, no needs
and no actions, and hides the composer, the Run and Driver groups and the invite. Everything an
agent wrote is shown as text; a URL becomes a link only when it is `https`. The page keeps the
newest 5,000 events; older ones leave the page, never the log.

A run without gVisor (`ALLOW_UNSANDBOXED=1`) puts a `Not sandboxed` banner above the page for as long as it is open.

## Approval card and rule classes

When a run is about to do something a human must clear, a card appears in the Needs you panel,
where it is decided; the raw events show the same request, read-only.

| Part | Rule |
|---|---|
| The card | Read top to bottom: **what the agent wants** (plain words), **why it stopped** (the rule that raised it), **if you approve / if you deny** (what each answer does), **the deadline** (`Decide by 14:30 (in 22 min); if nobody decides: the request expires and the agent is told no`, or `No deadline.`), and **whether you may decide**. Then, behind `details`, the raw command, the class, the run and the **raw action** as redacted text. All of the plain prose is fixed per rule code; the agent's words are never the reason. A link takes you to the call's row while the page holds it. `approve` and `deny` with an optional reason; the card leaves once the log records a decision, whoever made it |
| The rules | The broker names the rule by the approval's class: `forge.push` (a push to the forge), `forge.pr` (a pull request opened or changed), `forge.other` (a command outside the allowlist of shapes the broker can read as safe), `mcp.write` (an MCP tool not on the read-only list), `shell.high` (a command its harness flagged high risk), `egress.new` (a destination outside the run's egress allow-lists). Any other code reads as a generic policy stop. Denying, or letting the deadline pass, always tells the agent no and nothing of it runs |
| Who decides | An owner, or a member with the approver flag, in the web UI. The card says which case you are in: `You can decide`, `only approvers decide`, or, under four-eyes, `Waiting for another approver: you prompted this turn`. Others see the request but no buttons |
| First decision wins | The first valid decision stands; every later one, and a superseded request, answers `already_decided`. One that reaches the broker after the deadline answers `approval_expired`, even before the sweep has closed it |
| Four-eyes | When the room requires it, nobody who prompted the turn may decide it: not whoever requested the run, steered it, or wrote a queued message it consumed |
| Reason | Optional, up to 1 KiB, redacted. The agent reads it |
| Expiry | 30 minutes in an `attended` room; the room's configured delay (default 4 hours) in an `unattended` one. An expired request is denied |
| An expired card | At the deadline, by your browser's clock, the card stops offering a decision in place: `Expired` where the deadline was, and `No one decided by 16:30, so the agent was told no. It can ask again.` No approve, deny or reason; `details` stays, and the focus moves to the card if it sat on a button. It counts for neither the `Needs you` pill nor the status line from then on, as the server's `needsYou` drops it, and leaves when the broker's sweep records the expiry (within about 30 s). With only expired cards left, the panel's heading reads `Expired: no one decided` |
| Superseded | A request whose call already ran, or whose run has left, is closed without a decision |

Sources: `docs/api.md` (approvals, `decide`), `web/src/controls.ts` (`approvalCard`), `web/src/needs.ts`, `web/src/approval-help.ts` (the prose per rule code).

## Action refusal reasons

A refused action shows its reason in the dock. Source: `web/src/controls.ts`.

| Reason | What it means | What to do |
|---|---|---|
| `not_permitted` | Your role, or this client, does not allow it; or the factory refused you a run | Check the table above; ask an owner to invite you with a wider role |
| `stale_epoch` | Someone else holds the driver token now | Read the new holder, try again if it still applies |
| `rate_limited` | Over 10 actions a second, or over the fork limits | Wait and retry |
| `no_running_run` | Nothing is running to steer or interrupt | Queue the message for the next run |
| `room_busy` | A run is already running, or one was just requested and has not joined | Wait for it to join or end |
| `reviewer_needs_pr` | A reviewer has no PR to review | Give the PR's URL |
| `over_budget` | The factory refused the run: you are over your budget | See [the factory]({{< relref "/docs/concepts/factory.md" >}}) |
| `factory_unavailable` | The run could not be requested now | Retry |
| `bad_action` | The request was malformed: a message empty or over 16 KiB of UTF-8, or a give to someone who cannot drive | Shorten the message; give to a member who can drive, or the room's system holder |
| `not_queued` | The message was already delivered or removed | Nothing |
| `sealed` | The room is closed and takes no more actions | Fork it, if you own it or are an admin |
| `conflict` | The room changed at the same moment | Retry |
| `log_unavailable` | The room's log is unavailable | Retry |
| `already_decided` | Another approver decided first | Nothing |
| `approval_expired` | The decision reached the broker after the deadline; the request was denied as expired | Nothing: the agent may ask again |
| `four_eyes` | The room needs an approver who did not prompt the turn | Ask another approver |
| `not_permitted` on a protected-path push | Its approval needs an approver who writes to the repository on GitHub | Ask a maintainer |
| `access_unverified` | GitHub could not confirm you write to the repository, for a protected-path push | Retry |
| `too_large` | The fork would copy over 5,000 events or 32 MiB | Fork from an earlier message |

Other rooms-side outcomes: a `404` on the page means no such room or no access (the same
answer on purpose); creating a room fails with `400` for a data class or repository not
accepted, `404` when you cannot read the repository, `503` when your GitHub access cannot be
checked.
