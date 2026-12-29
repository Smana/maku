# A Suggestions tab for each repository

**Status:** design agreed with the owner on 29 December 2026. **From:** [the review of the whole feature](../reports/2026-12-29-recommendations-full-review.md).
**Amends:** [recommendations](2026-12-27-recommendations-design.md), R8, R13 and R14; [routine suggestions](2026-12-28-routine-suggestions-design.md), D1 and D3; and D42 of
[skills for task runs](2026-12-04-skills-for-task-runs-design.md). **Plan:** [plan B](../plans/2026-12-29-repository-suggestions-plan.md).

**Second of three,** after [the repairs](2026-12-29-recommendations-repairs-design.md) (A), whose routes it uses.

## Goal

One place says what would help this repository, loaded only when someone opens it. The bell keeps the person's own tips, and one line when a problem of theirs repeats.

<img src="assets/2026-12-29-recommendations/suggestions-tab.png" alt="The Suggestions tab of acme/web for a maintainer: problems that repeat, skills and upkeep routines" width="640">

*Captured from the tested copy, with made-up data.*

## Decisions

| # | Decision | Instead of |
|---|---|---|
| D1 | A **Suggestions** tab on the repository's page, read when opened | The bell, whole or one item at a time |
| D2 | The bell shows one line when a repeated problem touches the person's own tasks, with a link to the tab | Nothing there, or the fix itself |
| D3 | Only maintainers dismiss, for everyone, for 90 days, and the page says so | Three meanings of Dismiss |
| D4 | The 90 days also hold for skills. This replaces D42, where a dismissed one came back at the next failure | Coming back on new evidence |
| D5 | A skill from a trusted source is suggested only for a check that keeps failing | Guessing technologies from file paths |
| D6 | Upkeep routines ship in v0.67.0, on the Routines page and in the tab. One **Not now** hides both | April, or one page only |
| D7 | A problem nobody has sent shows only to the people concerned | Showing it to maintainers without names |

Chosen while writing, not asked: the order of the sections; three lines at most in the bell; five import cards at most; the bell's **Hide** lasts 90 days and is for that person alone.

## What is in the tab

| Section, in this order | Shown when | Who sees it | Its button |
|---|---|---|---|
| Problems that repeat | Three tasks had the same problem in 30 days | The people concerned; every reader once sent | **Send to maintainers** |
| Setup checks | No task has finished here, and something is missing | Maintainers | A link to the guide for each |
| Skills | A check keeps failing, or a skill is not used or does not help | Every reader | Files an issue that ends in a pull request |
| Upkeep routines | A routine's own free check finds at least two things to do | Maintainers who can set it up | **Set it up** opens the editor |

## Requirements

### SG1. Read when opened
Opening the tab asks four routes, each for this repository only. A section appears once those above it have answered, so nothing moves under the pointer. One that fails says so and leaves the others alone.
With nothing to show, the tab reads "Nothing to suggest right now".

### SG2. A press answers where it was made
The result, or "That was not saved. Try again.", shows on the card that was pressed, and the focus stays there. A failure keeps the card and its button.

### SG3. The words before the press
A repeated problem shows the exact text to be sent, says that the tasks are linked and that a teammate may guess, and that only the people concerned see it until then.

### SG4. One rule for Dismiss (D3, D4)
Maintainers see the button, everyone else does not, and the server checks. The introduction of the tab says that it hides the suggestion from everyone here for 90 days. Setup checks have one Dismiss for the list.

### SG5. Setup checks lead somewhere
Each links to its guide. "Day-one readiness" becomes "Setup checks".

### SG6. Skills from trusted sources (D5)
When a check has failed on enough tasks to raise a card and a trusted source has a skill for it that is not installed, a card offers **Import it with a pull request**. It files the import request for the maintainer to confirm;
nothing is copied by hand. The existing scan and review of an import do not change. The cards leave the Skills tab, which links here.

### SG7. Upkeep routines (D6)
The design of #1200 stays: evidence only, at least two findings, never on its own. Two changes: **Set it up** becomes the main button, and the tab asks for one repository.

### SG8. The bell's line (D2)

<img src="assets/2026-12-29-recommendations/bell-after.png" alt="The bell: two problems that repeat, then the person's own tips" width="640">

It appears while the problem is not sent, fixed or dismissed. **See the suggestion** opens the tab. **Hide** removes the line from this person's bell for 90 days and changes nothing for others. "Only you see these tips." stands
above the tips only. Opening the bell clears the dot. Both bells of a page share one request.

### SG9. Targets
Every link and button is 40 px high, and 44 on a phone.

## Interfaces

| Route | Change |
|---|---|
| `GET /api/advice` | Adds `repeated`: up to three `{"repository", "entry", "pain", "count", "new"}` |
| `POST /api/advice/tips` | `dismissed` on such an `entry` hides the line for the caller |
| `GET /api/advice/readiness` | Takes `?repository=`; answers `{"findings": [{"id", "title", "detail", "source"}]}` |
| `POST /api/advice/readiness/dismiss` | Hides them from everyone, for 90 days |
| `GET /api/skills/recommendations` | Cards with the rule `import`, and their `source` |
| `GET /api/routines/suggestions`, and the factory's | Accept `?repository=` |

**Database:** no change. The bell's marks are rows of `advice_tips`.

## Not included

- A count on the tab, or a list across repositories.
- A search of public skills.
- Suggesting `flaky-tests` or `dead-code`: their checks need more than a look.

## Done when

1. Opening any page asks for recommendations once, and nothing about a repository.
2. A developer, a maintainer and a maintainer with one of the tasks each see what the table above says.
3. A dismissal by one maintainer empties the card for another, and it returns after 90 days if it still holds.
4. **Not now** on the Routines page also removes the item from the tab, and the other way round.
5. At 1280 and 390 px, no target is under 40 and 44 px, nothing scrolls sideways, and no section moves once shown.
6. Every press can be made with the keyboard, and the focus stays on the card.
7. `task check` passes.
