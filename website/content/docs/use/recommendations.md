---
title: "Recommendations"
weight: 85
diataxis: how-to
description: "When a finished task went badly, Maku asks one optional question and offers one tip. What would help a whole repository is on that repository's Suggestions tab."
---

When a task goes badly for the person who started it, Maku shows one quiet line under the ended
room's outcome: an optional question, then one tip to try next time. A good task shows nothing.

## When Maku asks

Once, when the person who started the task opens an ended room where someone had to redo work:

- the pull request was closed without merging,
- the change was reverted,
- a person asked for changes (a run started by a human review),
- a person pushed their own commits before the merge (or updated the branch, which GitHub reports the same way),
- people stepped in at least twice during one run, or
- Maku handed the task back unfinished: a requirement was not met, its checks stayed red, or the
  review rounds ran out.

The line starts with the reason. Press **Nothing** when nothing was wrong: it brings no tip, and
tells the install how often the question is misplaced.

Tasks that stopped on a budget, stalled or got stuck skip the question and show the `smaller` tip
directly: Maku records that they stopped, and the tip only once you keep or dismiss it. Routines,
schedules, adopted updates and RunLore tasks never ask.

## Who sees it

Only the person who started the task: the room's owner when it is a person, otherwise whoever
added the label, otherwise the issue's author. An App never matches. Teammates opening the same
room see nothing, and sponsored callers get no tips.

## The built-in tips

Each answer maps to the first entry in file order whose condition holds and that you have not
dismissed for that repository. **Something else** and **Nothing** bring no
tip, only **Noted.** and **Change**.

| Entry | Answer | Condition | Tip |
|---|---|---|---|
| `scope` | Off course | No scope section | Next time, say what to leave alone: a path or a feature. |
| `plan-first` | Off course | Over 10 changed files | Next time, ask for a plan first. |
| `one-outcome` | Off course | Always | Next time, describe one result, and how you would see it. |
| `acceptance-check` | Not really done | No acceptance check | Next time, add an acceptance check: a command that must pass. |
| `edge-case` | Not really done | Always | Next time, name the case that was missed as a second check. |
| `split` | Hard to review | Over 10 changed files | Next time, hand over one part at a time. |
| `why` | Hard to review | Always | Next time, say which decision you want explained in the pull request. |
| `smaller` | Stopped | Always | Next time, narrow it: one file or one behaviour. |

## Next start and the bell

- **Add to my next task** keeps a tip for your next start on that repository. On **New task**,
  a kept tip with starter text prefills only when its repository matches your selection and the
  request is still empty; it is marked used when you submit **Plan**. **Dismiss** hides that entry
  for that repository.
- On **New task**, choosing a repository shows its tip once, before you press **Plan**. **Add** puts
  its words in the request and marks it used; the cross only hides the line. With the repository on
  **Auto** the tip comes with the plan: **Add** then changes your request, so press **Plan** again.
- Tips also appear once in `maku start` and the MCP start form.
- The **bell** icon sits beside the theme button (and in **More** on a phone) once you have a tip,
  or a problem of yours repeats. A dot marks what you have not seen; opening the panel clears it.
- When several tasks of a repository had the same problem and one of them is yours, the bell says so
  in one line, with a link to the repository's suggestions. **Hide** hides that line from your bell
  for 90 days, and from nobody else's.

## Suggestions for the whole repository {#repository-suggestions}

A repository's page (**Repositories**, then the repository, at `/policies/<owner>/<name>?tab=suggestions`)
has a **Suggestions** tab. It is read when you open it, and nothing changes until someone presses a button.

{{< themed-img light="/images/web-ui/suggestions-1280-light.png" dark="/images/web-ui/suggestions-1280-dark.png" width="1280" height="800" alt="A repository's Suggestions tab: repeated problems, setup checks, skill suggestions, and upkeep routines, each with its action and Dismiss button." >}}

| Suggestion | Shown when | Who sees it | Pressing its button |
|---|---|---|---|
| **Problems that repeat** | Three tasks had the same problem in 30 days | The people who started one of them. Once it is sent, everyone who can read the repository | Opens a pull request that adds a rule to `AGENTS.md`, or an issue |
| **Setup checks** | No task has finished here yet, and `AGENTS.md`, declared checks or an acceptance check in the issue template is missing | Maintainers | Links to the guide for each |
| **Skills** | A check keeps failing, or a skill is not used or does not help ([the rules]({{< relref "/docs/use/learning/skill-authoring.md#recommended-skills" >}})) | Everyone who can read the repository | Files an issue that ends in a pull request |
| **Upkeep routines** | A routine you have not set up would have work now ([how]({{< relref "/docs/use/automation/upkeep-routines.md#suggestions" >}})) | Maintainers who can set it up | Opens the routine's editor |

Only maintainers can dismiss a suggestion. That hides it from everyone on the repository for 90 days.

### When a problem repeats

- **Before it is sent**, only the people whose tasks had the problem see it, because their answers were
  private. One of them sends it. A maintainer who had none of the tasks does not see it yet.
- **Sending** shows the exact text first. It gives the number of tasks and links the latest 20. It
  names nobody, but a teammate who opens the tasks can see who started them. Sending twice opens
  nothing new, and a rule the repository already has is not sent.
- **After that**, everyone who can read the repository sees where it went. Closing it on GitHub
  counts as a no: Maku does not suggest it again for 90 days.
- **30 days after it is merged**, two counts say what changed, such as "Off course: 3 of 10 finished
  tasks before, 4 of 20 after". A count below 3 reads "fewer than 3", so that nobody's own answer
  shows. Maku draws no conclusion from them: a fix is suggested when a problem is at its worst, so
  some drop is normal.

## Controls and storage

- Turn off **After a task, ask what went wrong or suggest a tip** or **When I start a task, show a
  tip** at the bottom of the bell panel or anytime on `/system`. **Stop asking**, on the Slack message,
  turns off the first.
- Turn the feature off for the whole install with `human.recommendations.enabled: false`, or omit
  individual entries with `human.recommendations.disabledEntries`.
- Answers are deleted with their room, tips 90 days after their last change (dismissing clears the
  task reference immediately), and switches are kept, with the time of your last Slack message. Database
  rows are separated by the handlers, not per-user database roles: an operator with database access can
  read these rows.

## In Slack {#slack-and-weekly-digest}

**The question, as a private message.** When a task you started from Slack goes badly, the App asks you
the same question in a private message, with the same answers and the same tip.

- You get at most one message a day, one per task, and none for a question you have already met on the
  task's page. A task you started elsewhere brings no message: its question waits on its page.
- **Stop asking** turns the question off in Slack and on the web. `/system` turns it back on.
- Your Slack account must be linked, and a private repository's task is left out unless the install lets
  Slack name private repositories.

**A weekly line in a channel**, off by default. With `channels.<id>.adviceDigest.enabled: true`
([reference]({{< relref "/docs/reference/slack.md" >}})), the App posts one line on Monday at 09:00 UTC for
each repository that has something open, such as "acme/web has open suggestions for its maintainers", with
a link to its Suggestions tab. With nothing open it posts nothing.

The line never says how many, which ones, or whose tasks brought them. It counts what Maku can see with
nobody signed in: a sent fix that is still open on GitHub, a setup check, and a skill for a check that keeps
failing. A problem that nobody has sent yet is private, so it is left out. Routines and the other skill
suggestions are on the tab only.
