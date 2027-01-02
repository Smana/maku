---
title: "Manage routines in the web UI"
linkTitle: "Routines in the web UI"
weight: 25
diataxis: how-to
description: "Watch every bound upkeep routine on Routines, read one routine's runs and skips, run it now, pause or resume it, bind one from the catalog, and configure it in the guided configurator."
aliases:
  - /docs/use/routines-web-ui/
---

The **Routines** link in the header opens three pages: the routines bound to repositories you can
read, the catalog you bind from, and a page per routine. Anyone who can read a repository sees its
routines; **Run now**, **Pause**, **Resume** and **Configure** need write access on GitHub to that
repository. What routines are and how they are bounded: [Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}).

## Active routines (`/routines`) {#overview}

{{< themed-img light="/images/web-ui/routines-overview-1280-light.png" dark="/images/web-ui/routines-overview-1280-dark.png" width="1280" height="1138" alt="The Routines page: one row per active routine with its repository, mode, last and next check, 14-day outcomes and an Actions menu." >}}

One row per bound routine, those that need attention (`paused`, `half-open`) first. Each shows:

| Column | Means |
|---|---|
| **Mode** | What it opens: an issue, a draft or a pull request |
| **Last check** | When it last looked, and what came of it: a pull request, nothing to do, or why it started nothing |
| **Next check** | The next scheduled slot |
| **14 days** | Merged, closed, escalated and no-op runs, day by day |

Filter by repository, mode or state. **Browse catalog** opens the catalog. For maintainers, the
page also surfaces one **Suggested routine** line at a time when an unbound routine would have work
(**Set it up** opens the configurator; **Not now** hides it repository-wide for 90 days, here and on
the repository's **Suggestions** tab — see
[When Maku suggests a routine]({{< relref "/docs/use/automation/upkeep-routines.md#suggestions" >}})).

## Run now, pause and resume {#run-now}

The **Actions** menu of a row, and each routine's page, have the controls; every one asks you to confirm first.

| Button | Does |
|---|---|
| **Run now** | Starts one run, through the same guardrails as a scheduled one. Pick a mode for this run only (`propose`, `draft`, `pr`). A skip says why: open pull request limit, cooldown, upkeep budget, breaker |
| **Pause** | Stops scheduled and triggered runs until you resume; manual runs still work. Add a reason |
| **Resume** | Clears your pause, or a breaker that paused the routine |

From a terminal: `maku routine run|pause|resume <routine> --repo owner/name`.

## One routine's page {#detail}

Open a routine's name for `/routines/<owner>/<repo>/<routine>`:

{{< themed-img light="/images/web-ui/routine-detail-1280-light.png" dark="/images/web-ui/routine-detail-1280-dark.png" width="1280" height="916" alt="One routine's page: its schedule and limits, merge rate, cost per merge, open pull requests and next check, then its prompt and run history." >}}

| Section | Shows |
|---|---|
| Summary | Mode, schedule in words (`Mondays, 06:00 UTC`), merge rate, cost, breaker state, and the 14-day sparkline |
| **Prompt** | The prompt the routine runs with (the repository's, else the routine's **Default prompt**), its **Prompt SHA**, and **Edit prompt on GitHub ↗** |
| **Run history** | Each run: when, who or what requested it (scheduler, trigger, a person), its room and pull request, its cost and outcome |
| **Checks that started nothing** | Each skipped slot and why, in words: `Open PR cap reached for this routine.`, `Probe found no actionable work.`, `Daily upkeep budget exhausted.` |

`maku routine status` and `maku routine history` print the same.

## Bind a routine from the catalog (`/routines/catalog`) {#catalog}

{{< themed-img light="/images/web-ui/routines-catalog-1280-light.png" dark="/images/web-ui/routines-catalog-1280-dark.png" width="1280" height="1754" alt="The routine catalog for one repository: each routine with what it needs, its cost limit per run, and Enable or Configure." >}}

The catalog lists the starter routines and your platform's own, one line each. Open one to read what
it looks for, what it needs, where it differs from the defaults and which repositories already use
it. Pick a **Repository**, then **Enable**, or **Configure** where it is already bound.

## Configure a routine {#configurator}

The editor (`/routines/<owner>/<repo>/<routine>/edit`) says first whether you will get a YAML change
to commit or save it directly, then asks for what most routines need:

{{< themed-img light="/images/web-ui/routines-configurator-1280-light.png" dark="/images/web-ui/routines-configurator-1280-dark.png" width="1280" height="1803" alt="The routine configurator: how often it runs with its next checks, the mode, the limits and the instructions, ending in Check and show the YAML." >}}

1. **Schedule:** a preset or a cron line in UTC, with the next three checks in your time and UTC.
2. **Mode:** **Propose**, **Draft PR**, **Pull request** or **Disabled**.
3. **What it reads:** only for a routine that cannot run without it, such as a workflow file.
4. **Limits:** the cost limit per run and the open pull requests. You can only tighten the routine's.
5. **Instructions:** write `.github/maku/upkeep/<routine>.md`, or leave it empty to follow the
   routine's own. It is checked as you type: 4096 bytes at most, five `## ` sections at most, a
   `## Verify` checklist, no control or invisible characters.

**Advanced** holds the rest: the pause, the wait after a closed pull request (`1 d`, `12 h`), the
workflow, the skill, the package registries and when the routine pauses itself. A field left empty
keeps the routine's value, which the line under it gives. **Check and show the YAML** has the
factory check the binding and gives the `Repository` YAML to copy or download.

Where your platform allows it, **Save** stores the binding directly. A routine already
bound in Git has no **Save** here (`defined_twice`); `maku config export --routines` writes the
UI-saved bindings back as YAML. Event triggers (`on:`) are set in Git only
([What starts a run]({{< relref "/docs/use/automation/upkeep-routines.md#triggers" >}})).
