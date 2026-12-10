---
title: "Web UI"
weight: 10
description: "Watch rooms, steer runs, decide approvals, manage upkeep routines, and review lessons and run skills in the Maku web UI."
diataxis: how-to
aliases:
  - /docs/web-ui/
  - /docs/use/web-ui/
---

The web UI is the place to watch rooms, steer runs, decide approvals, fork, and manage upkeep routines. It is embedded in the broker behind oauth2-proxy; [maku]({{< relref "/docs/use/interfaces/cli.md" >}}) handles terminal reads, while steering and approvals stay here. See [Concepts]({{< relref "/docs/concepts/glossary.md" >}}) for room vocabulary and [Web UI reference and settings]({{< relref "/docs/reference/web-ui-settings.md" >}}) for standing matrices, `/policies`, `/system`, `/routines`, forks, themes and refusal codes.

## Signing in

| Step | What happens |
|---|---|
| Open `https://rooms.<domain>` | Browser reaches the broker ([Exposure]({{< relref "/docs/install/exposure.md" >}})) |
| oauth2-proxy | Signs you in via your identity provider (`SameSite=Strict` cookie) |
| Broker group check | `agents-member` reads permitted rooms; `agents-admin` owns and approves every room |
| Expired session | A `401` redirects back through `/oauth2/start` |

- **Neither group (`403`):** ask an operator to add you to `agents-member` ([Integration]({{< relref "/docs/install/integration.md" >}})).
- **Visibility follows GitHub:** members see rooms whose repositories their [linked GitHub account]({{< relref "/docs/install/github-link.md" >}}) can read (unlinked accounts see an empty list; unreadable rooms answer `404`). See [maku troubleshooting]({{< relref "/docs/reference/cli.md#troubleshooting" >}}).

Sources: `docs/api.md`, `internal/policy/policy.go`.

## The room list

Readable rooms appear in one table, `Needs you` first, then newest activity. Unsafe install settings show an alert banner above the list ([unsafe codes]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})).

{{< themed-img light="/images/web-ui/rooms-light.png" dark="/images/web-ui/rooms-dark.png" width="1280" height="800" alt="The room list: factory rooms from two repositories, the ones that need you first, each with its repository, status line, PR, last activity and room id" >}}

Columns show `Needs you`, `Task`, `Repository`, `Status`, `PR`, `Last activity` and `Room` ([room list columns]({{< relref "/docs/reference/web-ui-settings.md#room-list-columns" >}})). Click a row to open it, a header to sort, or **Search** to filter ([sorting and search]({{< relref "/docs/reference/web-ui-settings.md#sorting-and-searching-the-room-list" >}})). Auto-refresh defaults to 10 s (`Off`–`1 min`, slowing to 1 min in background tabs).

Filter buttons refetch from the API ([API]({{< relref "/docs/reference/api.md#8080--human-api" >}})): **mine**, **needs me** (`question`, `plan`, `review`, `blocked`, `failed`), a repository picker, and **closed** (`closed=1`, last 30 days).

### New task and Investigate with an agent

**New task** and **⋯ More** › **Investigate with an agent** open forms above the list:

- **New task** plans via `/api/handoffs` (prompt, served repository or Auto, optional **Plan first**, workflow pin, and **Don't use lessons for this task**) and previews `Outcome`, `Workflow`, `Will run`, `Cost`, any planner question, and the drafted issue — or every `dependsOn`-ordered slice for 2–5 PR plans (`wholePlans` defaults to on). Maintainers get **Start** (or **Start all N**, filing slices with `Waits for #N` markers); the factory runs only from broker-confirmed starts ([authorization]({{< relref "/docs/concepts/security.md#authorization" >}})).
- **Investigate with an agent** opens an interactive room tied to no issue.

| Field | Rule |
|---|---|
| Data class | `internal` or `public`, no default; fixed once created |
| Repository | `owner/name`, required; readable by GitHub collaborators |

The `Use maku from your terminal` fold gives copyable [maku]({{< relref "/docs/use/interfaces/cli.md" >}}) setup commands.

{{< themed-img light="/images/web-ui/cli-setup-light.png" dark="/images/web-ui/cli-setup-dark.png" width="1280" height="780" alt="The Use maku from your terminal fold: three numbered steps, install, point it at this broker and sign in, each in a code block with a Copy button" >}}

## The room page

{{< themed-img light="/images/web-ui/room-light.png" dark="/images/web-ui/room-dark.png" width="1280" height="800" alt="A room page during a live review: the run chip reads reviewer, its id, the model agent-default, the effort high and its age, then the budget, PR, issue, Dashboards and the Now line; the factory brief folded under Show more; the dock" >}}

Work a room top to bottom ([component reference]({{< relref "/docs/reference/web-ui-settings.md#room-page-components" >}})):

- **Title strip and workflow card:** Tier 1 shows workflow, status, active run, and `Needs you · N`; Tier 2 shows spend, PR/issue links, verdict, data class, driver, `Dashboards`, `Next`, and `Now`. Two-press **Stop** optionally discards the PR, branch, and issue. **Workflow** shows `Workflow`, `Will run`, `Cost`, and refused pins.
- **Clear `Needs you`:** decide approvals inline and act on `question` (**Answer**), `plan_confirmation` (**Accept the split** / **Run it whole**), `plan_review` (**Approve** / **Revise** / **Split**), and `recovery` (**Retry** / **Run again deeper**) cards when `human.roomActs` allows them. Cards unchanged after 30 s warn to check the room log.
- **Inspect context:** expand `Notes`, `How it was chosen`, `Merge policy`, `PR evidence` (folded checks, verdict, and changed files), `Raw events`, **N lessons** (recalled lessons with **Not relevant here** and writer-only **Stop**), and **Skills** (offered and loaded skills per run with writer-only **Stop**; [run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}})), or click any **Rail** node (`#run=<id>`) to filter events.
- **Steer, teach, or fork:** use **Controls** (`Run`, `Driver`, `Queued for the next run` — edit or withdraw queued notes before delivery — and `Room`) per [standings]({{< relref "/docs/reference/web-ui-settings.md#what-each-standing-may-do" >}}), click **Remember this** on a human steering message (writers only), manage rules on `/learning` ([lessons]({{< relref "/docs/use/learning/lessons.md" >}})), or **fork here** on any message ([forks]({{< relref "/docs/reference/web-ui-settings.md#forks" >}})).
- **Dock:** pick `Deliver to` (room chat, queue, or driver-only steer), toggle [theme]({{< relref "/docs/reference/web-ui-settings.md#theme" >}}), and confirm destructive acts (**Stop**, **interrupt**, **take**, **steer now**, **close room**) within 10 s.

Scrolling a finished room:

{{< hero-video clip="room-scroll" width="800" height="500" class="maku-clip-wide" alt="Scrolling down a factory room's conversation: the triager's scope, folded tool calls with their status, and state changes folded into turns." >}}

Folded brief and `Dashboards` chip:

{{< themed-img light="/images/web-ui/room-fold-light.png" dark="/images/web-ui/room-fold-dark.png" width="1280" height="800" alt="A factory room whose task brief shows its first lines under a fade and a Show more link; the strip ends with a Dashboards chip linking Room metrics and Run" >}}

Compact mobile layout:

{{< themed-img light="/images/web-ui/room-phone-light.png" dark="/images/web-ui/room-phone-dark.png" width="780" height="1688" class="maku-shot-phone" alt="The same room on a phone: the status line first, the title and the waiting lines clamped to two lines" >}}

## Approvals

Gated actions (`forge.push`, `forge.pr`, `forge.other`, `mcp.write`, `shell.high`, `egress.new`) open a `Needs you` card with fixed rule prose, deadline, and redacted `details` ([approval card and rule classes]({{< relref "/docs/reference/web-ui-settings.md#approval-card-and-rule-classes" >}})).

1. Check your standing (`You can decide`, `only approvers decide`, or `Waiting for another approver` under four-eyes).
2. Inspect `details` rather than agent chat prose.
3. Click **approve** or **deny** (optional reason ≤ 1 KiB). First valid decision wins; expired requests deny automatically (`30 min` attended, `4 h` unattended).

## Routines

Open **Routines** (`/routines`) to monitor and configure scheduled repository maintenance ([Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}), [Routines reference]({{< relref "/docs/reference/web-ui-settings.md#routines" >}})):

{{< themed-img light="/images/web-ui/routines-overview-1280-light.png" dark="/images/web-ui/routines-overview-1280-dark.png" width="1280" height="820" alt="Routines overview showing bound routines, 14-day outcome sparklines, merge rate, cost per merged PR, open PR counts, and maintainer controls" >}}

1. **Overview (`/routines`):** filter by repository, state, or mode; inspect 14-day sparklines, merge rate, `$/merged`, next run, and breaker state (`ok`, `half_open`, `paused`); click **Run now**, **Pause**, or **Resume**.
2. **Routine catalog (`/routines/catalog`):** browse shipped and custom `Routine` definitions, pick a target repository, and click **Enable** or **Configure**.
3. **Guided configurator (`/routines/<owner>/<repo>/<name>/edit`):** pick a delivery mode (`propose`, `draft`, `pr`, `disabled`), choose a UTC cron preset with live local/UTC preview, tighten bounds inside `Routine` ceilings, validate a repo prompt (`.github/agent-factory/upkeep/<name>.md`), and run **Check & Generate YAML** (or **Save to cluster** when `routines.uiWrite: true`).
4. **Detail & Run History (`/routines/<owner>/<repo>/<name>`):** inspect recent tasks, prompt SHA changes, and skip diagnostics.

## Learning

Open **Learning** (`/learning`) to manage a repository's lessons and run skills:

- **Lessons tab** ([repository lessons]({{< relref "/docs/use/learning/lessons.md" >}})): teach, browse, edit, stop, resume, or codify lessons filtered by state, showing scope, author, source, recalls, and not-relevant votes. When `learning.enabled` is off, the Lessons tab explains how to enable it and `/learning` opens on **Skills** when a factory is configured.
- **Skills tab** ([run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}), [author & recommend]({{< relref "/docs/use/learning/skill-authoring.md" >}})): opens with **Recommended** cards from repository history plus **Find more** for model-assisted cards; each card offers **Draft it**, **Copy prompt**, **Dismiss**, or (on removal cards) **Draft removal pull request**. Below the cards, each default-branch run skill shows offered/loaded counts, never-loaded flags, and its 30-day outcome line (merged, merged without revision, first review verdict). Open a skill to inspect its `SKILL.md`, files, loaded runs, stop history, and writer-only **Stop** / **Resume** controls.

{{< themed-img light="/images/web-ui/learning-1280-light.png" dark="/images/web-ui/learning-1280-dark.png" width="1280" height="1916" alt="Learning Lessons tab listing repository lessons with scope, recalls, ready-to-codify badge, and edit, stop, and codify actions" >}}

{{< themed-img light="/images/web-ui/skills-1280-light.png" dark="/images/web-ui/skills-1280-dark.png" width="1280" height="1880" alt="Learning Skills tab showing Recommended skill cards above offered, stopped, and never-loaded run skills" >}}

## Policies and System

<span id="settings-and-environment"></span>

Open **Policies** (`/policies`) for **Repositories**, **Evidence** (`/policies/evidence`), and **Approval memory** (`/policies/approval-memory`), or click the header gear icon (**System**, `/system`) for **Environment** (broker/factory versions and skew warning, sign-in mode, default harness, merge policy stage, hardening, routines UI write, install notices) and **Accounts** (`/link/github`, `/link/slack`) ([reference]({{< relref "/docs/reference/web-ui-settings.md#settings" >}})). Legacy `/settings*` bookmarks redirect.

{{< themed-img light="/images/web-ui/settings-env-1280-light.png" dark="/images/web-ui/settings-env-1280-dark.png" width="1280" height="760" alt="System environment panel with broker and factory versions and cluster settings" >}}

## When something fails

Refused actions show a reason code in the dock ([all refusal reasons]({{< relref "/docs/reference/web-ui-settings.md#action-refusal-reasons" >}})):

- **`not_permitted` / `four_eyes` / `access_unverified`:** check [standings]({{< relref "/docs/reference/web-ui-settings.md#what-each-standing-may-do" >}}), ask another approver, or ask a maintainer for protected-path pushes.
- **`stale_epoch` / `no_running_run` / `room_busy`:** refresh the driver holder, queue for the next run, or wait for a starting run.
- **Page and room errors:** `404` means missing or unreadable on GitHub; room creation returns `400` (bad class/repo), `404` (unreadable repo), or `503` (GitHub check failed).
