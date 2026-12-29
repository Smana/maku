# Routine suggestions: design

**Status:** design agreed with the owner on 28 December 2026 (Q9 to Q14). Built in #1200.
**Changed on 29 December:** it ships in v0.67.0, and the repository's [Suggestions tab](2026-12-29-repository-suggestions-design.md) shows it too. That replaces D1 and D3.
**After:** [stage 1 fixes](2026-12-28-recommendations-fixes-design.md). **Builds on:** [recommendations](2026-12-27-recommendations-design.md) and the
[upkeep routines](https://maku.build/docs/use/automation/upkeep-routines/).

## Goal

Tell someone who can turn a routine on that it would have work **today**, with the evidence, in one line on the Routines page.

```text
acme/web: 3 Renovate pull requests have failed checks for more than a day. #212 ↗ #219 ↗ #230 ↗
The renovate-red routine works on these.
[Set it up] [Not now]  Not now hides it for everyone on this repository for 90 days.
```

It never turns anything on. **Set it up** opens the existing editor, where a new binding starts in `propose`.

## Decisions

| # | Decision | Instead of | From |
|---|---|---|---|
| D1 | Spec and plan now, build in April | Right after the fixes, or never | Q9 |
| D2 | Suggest only on work found today | Guessing from the repository's files or from past tasks | Q10 |
| D3 | On the Routines page only | The bell, which is personal, or the repository page | Q11 |
| D4 | **Not now** counts for everyone on the repository, for 90 days | Per person, or for good | Q12 |
| D5 | At least two items | One, which is noisier, or three, which small repositories may never reach | Q13 |
| D6 | One small counter | Nothing, or figures per repository | Q14 |

## How it works

```mermaid
flowchart LR
  page["Routines page opens"] --> broker["Broker<br/>404 when recommendations are off"]
  broker --> api["Factory API<br/>repositories the caller can set up"]
  api --> look{"A look under<br/>6 hours old?"}
  look -->|yes| filter["Drop what is bound<br/>or was put off"]
  look -->|no| probe["The routine's own check<br/>GitHub reads, no model"]
  probe --> filter --> line["One line, most work first"]
```

## Requirements

### RS1. Only on evidence (D2, D5)
A routine is suggested when its own check finds at least two items on a repository that does not bind it. A binding in any mode counts, `disabled` included: someone said no.

| Check | What it counts | Links shown |
|---|---|---|
| `renovate-red` | The bot's pull requests open for a day with a failed check, five at most | The pull requests |
| `issues` (`kb-gaps`) | The author's gap issues with no entry yet | The issues, five at most |
| `dead-links` | Links that the last two link checks both found dead and that have an archived copy. Needs a class with that oracle | None |
| `none` (`doc-drift`, `dup-unifier`) | Never suggested: nothing is known before it runs | |
| `actions-findings` (`dead-code`, `flaky-tests`) | Not in this version: the repository must first name its workflow | |

An install's own routines are covered when they use one of the first three. A CI check that keeps failing does not suggest `flaky-tests`: it may simply be broken.

### RS2. Who sees it
People who can set the routine up: maintainers with write access, the same check as the editor. Everyone else gets an empty list.

### RS3. Where (D3)
On `/routines`, above the list, one at a time. A maintainer who never opens that page never sees it.

### RS4. Not now (D4)
Hides that routine on that repository for everyone for 90 days, and the line says so. Who pressed it and when is kept in the routine's state, beside its pause.

### RS5. When it ends by itself
Setting the routine up removes the line at the next page load. When the work is gone, the next look drops it, within six hours.

### RS6. Cost
Nothing runs on a timer. A look happens when a maintainer opens the page: at most every six hours per repository and factory replica, or ten minutes after a failure. It
stops after 20 seconds. It reads GitHub with the connection the routine uses, and uses no model and no tokens. The stop switch and the ownership fence apply.

### RS7. Safety
The answer holds counts, numbers, and names from the factory's own configuration. **No title, check name or link text from GitHub** is passed on: an outsider can write those.

### RS8. Failure
A repository that cannot be read is left out and logged. If the list cannot be read, the page looks as it does today.

### RS9. The switch
`human.recommendations.enabled: false` turns it off, with the rest.

### RS10. One counter (D6)
`maku_factory_routine_suggestions_total{kind, result}`. `kind` is the kind of check, and there is no repository and no person.

| `result` | Counted |
|---|---|
| `offered` | Once per suggestion sent to a page. When a repository has several, the page shows the next one after **Not now** |
| `put_off` | When someone presses **Not now** |
| `set_up` | At the next page load after the routine is bound, from the editor or from Git |

Each replica remembers only what it offered itself, and forgets it at a restart. So read shares, not exact totals: a check that is mostly put off should need more evidence, or go.

## Interfaces

| Route | Answer |
|---|---|
| `GET /v1/routines/suggestions`, `GET /api/routines/suggestions` | `{"suggestions": [{repository, routine, description?, probeKind, count, refs?}]}` |
| `POST …/routines/{owner}/{name}/{routine}/suggestion/dismiss` | `{repository, routine}` |

Either upgrade order is safe: until both sides have it, the page gets a 404 and shows nothing.

## Not included
Turning a routine on in one press, suggestions from what other repositories do, a line in the catalogue, a dashboard panel, and a model.

## Done when
1. Two red Renovate pull requests bring the line; one does not.
2. A bound or disabled routine is never suggested.
3. Someone without write access sees nothing, and cannot dismiss.
4. After **Not now** nobody sees it for 90 days.
5. With recommendations off, both routes answer 404.
6. The counter moves once for one suggestion, however often the page is opened.
