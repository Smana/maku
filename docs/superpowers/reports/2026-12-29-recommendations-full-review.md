# Recommendations: review of the whole feature

**Date:** 2026-12-29. **Read at:** `b88dc0b9` (`v0.67.0-rc.3`), after stages 2 and 3 merged (#1205 to #1209). **Follows:** [the review of stage 1](2026-12-28-recommendations-review.md).

**Leads to:**

| | Spec | Plan |
|---|---|---|
| A | [The bell and the fixes, repaired](../specs/2026-12-29-recommendations-repairs-design.md) | [Plan A](../plans/2026-12-29-recommendations-repairs-plan.md) |
| B | [A Suggestions tab for each repository](../specs/2026-12-29-repository-suggestions-design.md) | [Plan B](../plans/2026-12-29-repository-suggestions-plan.md) |
| C | [The question and the weekly line in Slack](../specs/2026-12-29-slack-recommendations-design.md) | [Plan C](../plans/2026-12-29-slack-recommendations-plan.md) |

## Conclusion

**Stage 1 is sound. Stages 2 and 3 are not ready to ship.** The question after a bad task, its tip and the line at the next start work and stay small. What was added on 29 December has parts that never run,
parts that fail in silence, and one bell that now holds everything.

| What | Findings |
|---|---|
| Does not work | N1 to N6 |
| Says something untrue, or shows more than it says | N7 to N13, N22 |
| Takes too much room or time | N14 to N21 |

The owner decided on 29 December that v0.67.0 ships all of it, repaired first. Two choices shape the repair:

- **What concerns the team moves to the repository's own page.** The bell goes back to the person's own tips.
- **Maku shows counts and lets people conclude.** It no longer says that a fix helped.

## How it was checked

| Check | Done |
|---|---|
| The code of `internal/advice`, `internal/skillrec`, the routes, the factory's side, the Slack App, the web pages and #1200 | Read |
| The pages in Chromium at 1280 and 390 px, light, with a fake API; dark for the bell | Rendered, measured, every button pressed |
| Broker and factory behaviour | Short throwaway tests, deleted since |
| GitHub's search behind the public skills link | Two queries |
| A screen reader, a live cluster, a real Slack workspace | **Not checked** |
| Real usage numbers | **None exist yet** |

## Findings

"Seen" says how: **B** in a browser, **T** by a test or a live query, **C** by reading the code. "Plan" is the plan that repairs it.

### Does not work

| # | Finding | Seen | Where | Plan |
|---|---|---|---|---|
| **N1** | **Send to maintainers and Dismiss close the bell without a word.** The panel redraws itself first. The page then asks whether the press was inside it, and the pressed button is no longer there. The result, or the error, is never seen, and the keyboard focus is lost | B | `web/src/disclosure.ts:19` | A |
| **N2** | **"Did it help?" never runs.** Nothing tells Maku that a fix merged, so none ever leaves "sent". One that a maintainer closes never comes back | C | `internal/store/advice_fixes.go:216` | A |
| **N3** | **The model pass has no caller.** The setting is accepted and does nothing; the documentation says it works | C | `internal/advice/modelpass.go` | A |
| **N4** | **A fix backed by more than 20 tasks is refused.** The broker sends them all, the factory takes 20 at most | T | `internal/factory/api/advice_fixes.go:82` | A |
| N5 | "Review on Skills tab" leads nowhere for a skill to import: that tab does not list it | B | `web/src/bell.ts:332` | B |
| N6 | A task that Maku stopped counts towards a repeated problem only if the person keeps or dismisses its tip | C | `internal/humanapi/advice.go:190` | A |

### Says something untrue, or shows more than it says

| # | Finding | Seen | Where | Plan |
|---|---|---|---|---|
| **N7** | **One person's Dismiss hides a fix from everybody, and nothing says so.** The panel is headed "Only you see these." | B, T | `web/src/bell.ts:86`, `internal/humanapi/advice_fixes.go:288` | A, B |
| N8 | "Filed anonymously — nobody is named" leaves out that the tasks are linked, and each task's page shows who started it. The text to be sent is not shown | B | `web/src/bell.ts:241` | A, B |
| **N9** | **The before and after counts look only at tasks whose author answered.** A real drop from 3 in 10 to 1 in 20 reads "3 of 5 tasks before, 1 of 1 after — no change" | T | `internal/humanapi/advice_fixes.go:207` | A |
| **N10** | **The weekly digest posts how many tasks went wrong, and how, to a whole channel, with no minimum.** In a small team, "off course: 1" points at one person | C | `internal/humanapi/advice_digest.go:34` | C |
| N11 | The private Slack message has no way out and no limit. It says nothing when a press fails, uses other words than the page, and says "won't be suggested again" when it is 90 days | C | `internal/chat/slack/advice.go` | C |
| N12 | A chat app acts for a linked person whom it names. That is needed, but the security page says such callers are refused | C | `internal/humanapi/advice.go:89` | C |
| N13 | If saving fails after the issue was opened, the next press opens a second one | T | `internal/factory/api/advice_fixes.go` | A |
| N22 | A rule that `AGENTS.md` already has is shown as "Sent to maintainers" | C | `web/src/bell.ts:254` | A, B |

### Takes too much room or time

| # | Finding | Seen | Where | Plan |
|---|---|---|---|---|
| **N14** | **For a maintainer, the bell holds 2,477 px of content in a 628 px window,** with 17 links and 10 buttons; 3,305 px on a phone. What to act on sits below the history | B | `web/src/bell.ts` | A, B |
| N15 | The dot never goes away while a fix or a setup check is open | B | `web/src/bell.ts:74` | A |
| N16 | The bell appears for a maintainer who has nothing but the public search link | B | `web/src/bell.ts` | A |
| **N17** | **Every page load asks GitHub and the database about every repository.** With 10 repositories, one bell costs 90 database reads and 30 calls to the factory, and each page mounts two bells | T | `internal/humanapi/advice_skills.go:96` | A |
| N18 | The bell waits for the slowest of four answers (4.4 s in the test), then shifts the header by 48 px | B | `web/src/bell.ts:56` | A |
| N19 | The same skill card shows in the bell and on the Skills tab. "Copy import draft" must be pasted into an issue by hand | B | `web/src/bell.ts:335` | B |
| N20 | Setup checks offer Dismiss and no way to act. "Day-one readiness" and "Open PR" are Maku's words, not the reader's | B | `web/src/bell.ts:272` | B |
| N21 | Links in the panel are 26 px high, and 20 px on #1200's line. The design system asks for 40, and 44 on a phone | B | `web/src/app.css:2841` | B |

**The public skills link** opens a repository search, which reads names, descriptions and topics only
([GitHub](https://docs.github.com/en/search-github/searching-on-github/searching-for-repositories)). For Terraform, Kubernetes and TypeScript it finds 0 results, while a code search for `SKILL.md` with the same
words finds 7,568. The technologies are guessed from paths: `docs/charts/sales.png` counts as Helm, `ui/container.css` as Docker. The owner chose to remove it (plan A).

**Fine as they are:** the question in the room, the tip at the next start, the contrast of the text (6.4 at least in light, 7.8 in dark), and no sideways scrolling between 700 and 1024 px.

## Against common practice

| Practice | What it says | Maku today | After the plans |
|---|---|---|---|
| Who may dismiss for all | On Google Cloud a dismissal is "typically applied by an administrator who has invalidated" the recommendation ([Recommender](https://docs.cloud.google.com/recommender/docs/key-concepts)) | Any developer with one of the tasks | A maintainer |
| When to show a dot | Not when "there is no action" for the person ([HMRC](https://design.tax.service.gov.uk/hmrc-design-patterns/notification-badge)); it goes as soon as things are read ([SSW](https://www.ssw.com.au/rules/consistent-notifications)) | It stays while anything is open | It goes when the bell opens |
| How small a group may be shown | Five answers by default, never under three ([Viva Glint](https://learn.microsoft.com/en-us/viva/glint/setup/manage-confidentiality-thresholds)) | No minimum | Below three reads "fewer than 3"; the weekly line has no count |
| Judging before and after | Things chosen when they peak "trend back toward the average"; without a comparison group one "would have erroneously concluded" that the action worked ([J-PAL](https://www.povertyactionlab.org/blog/2-27-24/regression-mean-what-it-and-why-it-matters-impact-evaluations)) | "No change", from a handful of answers | Two counts, and "Some drop is normal" |
| How often an app may write to a person | Offer a digest, and show "messaging preferences often" ([Slack](https://docs.slack.dev/surfaces/app-design)) | No limit, no way out | One a day, with **Stop asking** |
| Suggestions made by a bot | Developers configure Dependabot to get fewer notifications, and 11.3% of the projects studied had dropped it for another tool ([study](https://arxiv.org/abs/2206.07230)) | One long list | Loaded when asked for, in a fixed order |

The first review covers timing, explanations and reasons to interrupt.

## Should Maku suggest upkeep routines?

Yes, and it is already built in [#1200](https://github.com/Smana/maku/pull/1200): a routine is suggested only when its own free check finds at least two things to do today, such as "4 Renovate pull requests
have failed checks for more than a day". The review found two small faults there: the link is quieter than **Not now**, and its targets are 20 px high.

The owner decided to ship it in v0.67.0 on both pages: the line on **Routines** stays, and the repository's Suggestions tab lists the same item. One **Not now** hides both. #1200 conflicts with `main`; plan B
starts by replaying it.

## The interface in detail

<img src="../specs/assets/2026-12-29-recommendations/bell-before.png" alt="The maintainer's bell in v0.67.0-rc.3, unrolled: tips, history, repository fixes, day-one readiness and skills, one under the other" width="260" align="right">

⚠️ DEGRADED: single-context (no second agent, to keep the load on the machine low). One reviewer read, measured and judged, so the scores have no second opinion.

### Design health: 17/40, poor

| # | Heuristic | Score | Why |
|---|---|---|---|
| 1 | Visibility of system status | 1 | A press closes the bell and says nothing (N1) |
| 2 | Match with the real world | 2 | "Day-one readiness", "No acceptance check issue template" (N20) |
| 3 | User control and freedom | 1 | One person hides for all (N7); Slack has no way out (N11) |
| 4 | Consistency | 1 | Dismiss means three things; Slack and the page use other words |
| 5 | Error prevention | 2 | The text is not shown before it is sent (N8); a retry files twice (N13) |
| 6 | Recognition over recall | 2 | An import is a text to copy and paste elsewhere (N19) |
| 7 | Flexibility and efficiency | 2 | 17 links, and the useful ones last |
| 8 | Minimalist design | 1 | Four times the height of its window (N14) |
| 9 | Error recovery | 2 | Good for tips; never seen for fixes; absent in Slack |
| 10 | Help and documentation | 3 | Good pages and sources, except the model pass (N3) |

**Is it specific to Maku?** The parts that work are: one sentence, one reason, one button that writes the words for you. The bell is a generic feed. **Detector:** one alert, on the Inter typeface, which the design
system chose; a false positive. **The biggest gain:** give the team's suggestions a page of their own.

**Who trips, and where**

| Person | What goes wrong |
|---|---|
| A developer whose task went off course | Presses **Send to maintainers**. The panel closes. They cannot tell whether it was sent, press again, and lose the panel again |
| A maintainer of ten repositories | Opens the bell for one problem and scrolls past two histories to find it. Dismisses it for themselves, and hides it from the team |
| Someone on a phone, or with a keyboard | Meets 26 px links in a 3,305 px list, and loses the focus at each press |

### Details, by principle

Full mode, on `web/src/bell.ts`, `advice.ts`, `newtask.ts`, `skill-recs.ts`, `routine-suggest.ts` (#1200) and their rules in `app.css`: TypeScript without a framework, plain CSS with tokens.

| Category | Looked at | Result |
|---|---|---|
| Typography | Headings, wrapping, numbers | 1 |
| Surfaces | Radius, targets, spacing | 2 |
| Animations | Opening the panel, the header | 1 |
| Icons | The bell and its dot | Clear |
| Performance | Transitions, `will-change` | Clear |

| Principle | Severity | Where | Before | After | Why |
|---|---|---|---|---|---|
| Minimum hit area | MEDIUM | `web/src/app.css:2841` | Links of 26 px in the panel | 40 px, 44 on a phone, by a pseudo-element | Missed on a phone |
| Minimum hit area | MEDIUM | `web/src/routine-suggest.ts` (#1200) | Pull request links of 20 px | The same | The same |
| No shift on load | MEDIUM | `web/src/bell.ts:168` | The bell appears late and pushes the header by 48 px | Room is kept from the second page on | A press lands on the wrong button |
| Hierarchy | LOW | `web/src/bell.ts:86` | "Only you see these." above everything | Above the person's own tips only | It is untrue of the rest |

**Considered and left alone**

| Where | Idea | Why not |
|---|---|---|
| `web/src/bell.ts` | A number on the dot | Nothing in the bell is urgent (R8) |
| `web/src/bell.ts` | Animate the panel | It opens often, and motion would add nothing |
| `web/src/app.css:2822` | A wider panel | Less in it is the real answer |

```text
## web/src/bell.ts
web/src/bell.ts:86 - "Only you see these." heads items that others see
web/src/bell.ts:241 - "—" in a sentence that hides a fact: say that the tasks are linked
web/src/bell.ts:272 - "Day-one readiness" → "Setup checks"
web/src/bell.ts:335 - "Copy import draft" → a button that starts the import

## web/src/disclosure.ts
web/src/disclosure.ts:19 - a press that redraws the panel closes it: use composedPath()

## web/src/app.css
web/src/app.css:2841 - links in .bell-panel miss --hit

## web/src/advice.ts, web/src/newtask.ts
✓ pass
```

**Verified:** every press at both widths, the focus after it, the size of each target, the panel's height, the header's shift. **Not verified:** a screen reader, a real phone, motion at 10% speed.
**Verdict: Block,** until N1 is repaired.
