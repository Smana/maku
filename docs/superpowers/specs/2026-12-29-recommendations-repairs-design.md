# Recommendations, repaired: the bell and the fixes

**Status:** design agreed with the owner on 29 December 2026. **From:** [the review of the whole feature](../reports/2026-12-29-recommendations-full-review.md); N1 to N22 are its findings.
**Amends:** [recommendations](2026-12-27-recommendations-design.md), R8, R11, R12, R14 and stage 3. **Plan:** [plan A](../plans/2026-12-29-recommendations-repairs-plan.md).

**First of three.** It repairs what the broker and the factory do. The [Suggestions tab](2026-12-29-repository-suggestions-design.md) (B) then gives the fixes a page, and
[Slack](2026-12-29-slack-recommendations-design.md) (C) follows. v0.67.0 waits for all three.

## Goal

A press does what it says and says what it did. The bell is about one person again. A fix for a repository is sent once, followed to its end on GitHub, and never judged from a handful of answers.

## Decisions

| # | Decision | Instead of |
|---|---|---|
| D1 | v0.67.0 ships stages 2 and 3, repaired first. The condition on 30 days of real use is dropped | Shipping them turned off, or reverting them |
| D2 | What concerns the team leaves the bell for the repository's page | One bell for both |
| D3 | Only a maintainer dismisses a fix. It hides it from everyone for 90 days | Any developer with one of the tasks |
| D4 | Two counts, before and after, and no verdict. No rule is replaced because of them | "Helped" and "no change" |
| D5 | The model pass goes: code, setting and documentation. Its design stays in the first spec | Finishing it, or keeping unused code |
| D6 | The link to public skills goes | One link per technology, to a search that works |
| D7 | Until someone sends a fix, only the people whose tasks brought it see it | Showing it to maintainers without names |
| D8 | After a fix, a count below 3 reads "fewer than 3" | The number, which could tell one person's answer |

Chosen while writing, not asked: a fix that a maintainer closes on GitHub counts as a dismissal, and so does a rule that `AGENTS.md` already has. A merged fix is listed for 90 days.

## The life of a fix

```mermaid
stateDiagram-v2
  [*] --> Open: 3 tasks, the same problem, 30 days
  Open --> Sent: one of the people concerned sends it
  Open --> Dismissed: a maintainer among them
  Sent --> Merged: merged, or the issue is done
  Sent --> Dismissed: closed without merging
  Dismissed --> Open: after 90 days, if it still repeats
  Merged --> [*]: after 90 days
```

| State | Who sees it |
|---|---|
| Open | The people with one of the tasks, and nobody else |
| Sent, merged | Everyone who can read the repository, as on GitHub |
| Dismissed | Nobody |

Nothing runs in the background. What became of a sent fix is read from GitHub when someone looks at the list.

## Requirements

### RP1. A press never closes its own panel (N1)
A press that redraws the panel leaves it open, and the message shows there. The rule holds for every panel that closes on a press outside it, not only the bell.

### RP2. The bell is personal again (D2; N7, N14 to N18)
It holds the person's own tips and the two switches, as in stage 1, and reads one route. The dot is about tips only, so opening the bell clears it. "Only you see these." is true of everything in it.

### RP3. One repository at a time (N17)
The list of fixes takes a repository and answers for that one. The caller must be able to read it on GitHub. Nothing is computed for repositories that nobody is looking at.

### RP4. Who sends, who dismisses (D3, D7; N7)
Sending and dismissing both need one of the tasks. Dismissing also needs write access. A maintainer who has none of the tasks has nothing to dismiss: they do not see the fix before it is sent, and close it on GitHub after.

Once dismissed, sending answers "The maintainers of this repository have dismissed this suggestion."

### RP5. Sent once, with its words known in advance (N4, N8, N13, N22)
- The list carries `text`: the exact rule, or the exact advice of the issue. A page can show it before the press.
- It gives the number of tasks, and links the latest 20.
- It names nobody. A teammate who opens the tasks can see who started them, and the page and the documentation say so.
- Pressing twice, or after an error, opens nothing new. A rule goes to the one open rules pull request, as before. An issue carries a hidden marker, and the factory looks for it first. If it cannot look, it files nothing.
- A rule that `AGENTS.md` already has answers `already`: nothing is sent, and it is hidden for 90 days.

### RP6. Followed to its end (N2)

| On GitHub | In Maku |
|---|---|
| The rules pull request is merged, or the issue is closed as completed | Merged |
| Closed any other way, or deleted | Dismissed for 90 days: it counts as a no |
| GitHub cannot be read within 5 seconds | Still sent; the next visit asks again |

### RP7. Counts, and no verdict (D4, D8; N9)
Before sending, Maku counts the repository's finished tasks of the last 30 days, and those with this problem. Thirty days after the merge it counts again.

```text
Off course: 3 of 10 finished tasks before, 4 of 20 after.
Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after.
Off course: 3 of 10 finished tasks before. Too few finished tasks since to compare.
```

- **Finished** means every task that can raise the question, whether or not its author answered. Routines, schedules and dependency updates do not count.
- Fewer than 3 finished tasks after the merge is too few to compare.
- No word says whether the fix worked. A fix is suggested when a problem is at its worst, so some drop is normal.

### RP8. A stopped task counts by itself (N6)
Maku knows why such a task ended, so it records that as soon as the person opens the task's page. The tip itself is still saved only once they keep or dismiss it.

### RP9. The model pass goes (D5; N3)
Code, `human.recommendations.modelPass` and documentation. A configuration that still has the key fails at start, as any unknown key does. It only ever existed in release candidates.

### RP10. The public skills link goes (D6; N16)
With the code that guessed technologies from paths, and the route that served skills to the bell. Skills from trusted sources come back in spec B.

## Interfaces

| Route | Change |
|---|---|
| `GET /api/advice/fixes` | Takes `?repository=owner/name` (`400` without it, `403` for someone who cannot read it). Adds `text`, `canDismiss` and `outcome`; the old `impact` object goes |
| `POST /api/advice/fixes` | Answers `{"status": "sent" or "already", "kind", "url"?}`. `dismiss` needs write access. `409` once dismissed |
| `GET /api/advice/skills` | Removed |
| Factory: `GET /v1/advice/fixes/state` | New: `?repository=&kind=&number=` → `{"state": "open", "done" or "closed", "at"?}` |

`maku_rooms_advice_fixes_total` has the results `sent`, `already`, `dismissed`, `merged`, `closed`, `error` and `other`.

**Database:** no change. `advice_fixes` already has every column.

## Not included

- The page: spec B. **Between the two, the web shows no suggestion for the team.** Do not cut a release there.
- A fix for "Something else": Maku does not know what it was.
- Telling people when their fix is merged. The list says it.

## Done when

1. At 1280 and 390 px, a press in the bell leaves it open, with its message and the keyboard focus inside.
2. A maintainer with nothing but suggestions for their team sees no bell.
3. A developer with one of the tasks can send a fix and cannot dismiss it. A maintainer without one sees nothing until it is sent.
4. A fix backed by 25 tasks is sent, says 25, and links 20.
5. With the broker's record failing after the issue is opened, a second press returns the same issue.
6. A fix closed on GitHub leaves the list, and comes back after 90 days if the problem still repeats.
7. A problem that falls from 3 tasks in 10 to 1 in 20 reads "3 of 10 finished tasks before, fewer than 3 of 20 after."
8. `grep -ri "modelPass\|public skills"` finds nothing in the code or the documentation, outside `docs/superpowers`.
9. `task check` passes.
