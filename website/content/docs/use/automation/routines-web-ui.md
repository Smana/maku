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

{{< themed-img light="/images/web-ui/routines-overview-1280-light.png" dark="/images/web-ui/routines-overview-1280-dark.png" width="1280" height="1376" alt="The Routines overview: one card per bound routine with its 14-day outcomes, merge rate, cost per merged pull request, open pull requests, next run and breaker state, and Run now, Pause and Configure buttons." >}}

One card per bound routine, those that need attention (`paused`, `half-open`) first. Each shows:

| Figure | Means |
|---|---|
| 14-day outcomes | Merged, closed, escalated, no-op and skipped runs, day by day |
| **Merge rate** | Merged pull requests over finished runs: what the yield breaker watches |
| `$/merged` | Upkeep spend per merged pull request |
| **Open PRs** | Against the routine's `maxOpenPRs` |
| **Next run** | The next scheduled slot, in UTC and your local time |

Filter by repository, mode or state. **Browse catalog** opens the catalog.

## Run now, pause and resume {#run-now}

Each card, and each routine's page, has the controls; every one asks you to confirm first.

| Button | Does |
|---|---|
| **Run now** | Starts one run, through the same guardrails as a scheduled one. Pick a mode for this run only (`propose`, `draft`, `pr`). A skip says why: open pull request limit, cooldown, upkeep budget, breaker |
| **Pause** | Stops scheduled and triggered runs until you resume; manual runs still work. Add a reason |
| **Resume** | Clears your pause, or a breaker that paused the routine |

From a terminal: `maku routine run|pause|resume <routine> --repo owner/name`.

## One routine's page {#detail}

Open a card's name for `/routines/<owner>/<repo>/<routine>`:

{{< themed-img light="/images/web-ui/routine-detail-1280-light.png" dark="/images/web-ui/routine-detail-1280-dark.png" width="1280" height="862" alt="One routine's page: its summary figures and outcome sparkline, the prompt it runs with and its SHA, the run history and the skip diagnostics." >}}

| Section | Shows |
|---|---|
| Summary | Mode, schedule in words (`Mondays, 06:00 UTC`), merge rate, cost, breaker state, and the 14-day sparkline |
| **Prompt** | The prompt the routine runs with (the repository's, else the routine's **Default prompt**), its **Prompt SHA**, and **Edit prompt on GitHub ↗** |
| **Run history** | Each run: when, who or what requested it (scheduler, trigger, a person), its room and pull request, its cost and outcome |
| **Skip & refusal diagnostics** | Each skipped slot and why, in words: `Open PR cap reached for this routine.`, `Probe found no actionable work.`, `Daily upkeep budget exhausted.` |

`maku routine status` and `maku routine history` print the same.

## Bind a routine from the catalog (`/routines/catalog`) {#catalog}

{{< themed-img light="/images/web-ui/routines-catalog-1280-light.png" dark="/images/web-ui/routines-catalog-1280-dark.png" width="1280" height="2120" alt="The routine catalog: each shipped and custom routine with its probe, workflow, ceilings, data class and the repositories already using it, and a target repository picker." >}}

The catalog lists the starter routines (`catalog`) and your platform's own (`custom`), each with its
probe, workflow, ceilings, data class, default prompt and the repositories already using it (its
**Consumers**). Pick a **Target repository**, then **Enable on repository** or **Configure on
repository** to open the configurator.

## Configure a routine {#configurator}

The configurator (`/routines/<owner>/<repo>/<routine>/edit`) shows the routine's definition read-only
beside the binding you edit:

{{< themed-img light="/images/web-ui/routines-configurator-1280-light.png" dark="/images/web-ui/routines-configurator-1280-dark.png" width="1280" height="2290" alt="The guided routine configurator: delivery mode cards, the UTC schedule with its next runs, bounds and the yield breaker, the repository prompt editor beside the default prompt, and Check and Generate YAML." >}}

1. **Delivery mode:** **Propose**, **Draft PR**, **Pull request** or **Disabled**.
2. **Schedule (UTC):** a frequency preset or a cron line, with the next three runs in UTC and local
   time. **Pause scheduled runs** keeps manual runs.
3. **Bounds, parameters & yield breaker:** the open pull request limit, cost per run, cooldown, the
   probe's inputs (workflow file, artifact, findings file, issue or pull request author), and the
   merge policy class. You can only tighten the routine's ceilings.
4. **Repository prompt:** write `.github/agent-factory/upkeep/<routine>.md` beside the default prompt.
   It is checked as you type: 4096 bytes at most, five `## ` sections at most, a `## Verify`
   checklist, no control or invisible characters. **Create on GitHub ↗** or **Edit on GitHub ↗**
   opens it there.
5. **Check & Generate YAML:** the factory validates the binding, and you copy or download the
   `Repository` YAML to commit.

Where your platform allows it, **Save to cluster** stores the binding directly. A routine already
bound in Git stays read-only here (`defined_twice`); `maku config export --routines` writes the
UI-saved bindings back as YAML. Event triggers (`on:`) are set in Git only
([What starts a run]({{< relref "/docs/use/automation/upkeep-routines.md#triggers" >}})).
