---
title: "Recommendations"
weight: 85
diataxis: how-to
description: "When a finished task went badly, Maku asks one optional question, offers one tip from the built-in catalogue, shows it at the next start, and keeps your history behind the bell."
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
- The **bell** icon sits beside the theme button (and in **More** on a phone) once you have at
  least one tip. A dot marks tips you have not seen; opening the panel clears it.

## Fixes for the whole repository

When three tasks of a repository had the same problem in 30 days, Maku suggests a change to the
repository itself. The [fixes routes]({{< relref "/docs/reference/api.md" >}}) serve it:

- **Before it is sent**, only the people whose tasks had the problem see it. One of them sends it,
  or a maintainer among them dismisses it for everyone, for 90 days.
- **Sending** opens a pull request that adds a rule to `AGENTS.md`, or an issue. It gives the number
  of tasks and links the latest 20. It names nobody, but a teammate who opens the tasks can see who
  started them. Sending twice opens nothing new, and a rule the repository already has is not sent.
- **After that**, everyone who can read the repository sees where it went. Closing it on GitHub
  counts as a no: Maku does not suggest it again for 90 days.
- **30 days after it is merged**, two counts say what changed, such as "Off course: 3 of 10 finished
  tasks before, 4 of 20 after". A count below 3 reads "fewer than 3", so that nobody's own answer
  shows. Maku draws no conclusion from them: a fix is suggested when a problem is at its worst, so
  some drop is normal.

## Controls and storage

- Turn off **After a task, ask what went wrong or suggest a tip** or **When I start a task, show a
  tip** at the bottom of the bell panel or anytime on `/system`.
- Turn the feature off for the whole install with `human.recommendations.enabled: false`, or omit
  individual entries with `human.recommendations.disabledEntries`.
- Answers are deleted with their room, tips 90 days after their last change (dismissing clears the
  task reference immediately), and switches are kept. Database rows are separated by the handlers,
  not per-user database roles: an operator with database access can read these rows.

## Slack and weekly digest {#slack-and-weekly-digest}

- **Private Slack DM question:** when a non-routine task ends and its starter has a linked Slack
  account, `maku-slack` checks `GET /api/rooms/{id}/advice` and, when a rework signal fired, sends
  a single private DM to that person alone (never a channel post, never to teammates) with the
  signal, **What went wrong?**, and the answer buttons. Clicking an answer updates the DM in place
  with the offered tip and **Add to my next task** / **Dismiss** buttons.
- **Weekly maintainer digest (off by default):** enable `channels.<id>.adviceDigest.enabled: true`
  in `maku-slack` (weekly UTC schedule `0 9 * * 1` by default) to post a concise Block Kit summary
  from `GET /api/advice/digest?repository=<owner/name>&days=7`. The digest reports aggregate counts
  only (answers by pain kind, tips offered/used, and fixes sent), skips quiet weeks with zero
  activity, and never names or lists any individual.
