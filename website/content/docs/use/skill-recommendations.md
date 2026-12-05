---
title: "Skill recommendations"
weight: 76
description: "The Skills tab's Recommended cards, what each rule needs, Draft it, Copy prompt, Dismiss, Find more, and each skill's outcome line."
diataxis: how-to
---

The Skills tab opens with **Recommended**: places where a skill would likely help, found from the
repository's own history.

| Card | Shown when |
|---|---|
| Lessons on one class | 3 or more active lessons share a class |
| Lessons on the same paths | 3 or more active lessons cover overlapping paths |
| An often recalled lesson | a lesson was recalled in 10 or more runs |
| A recurring CI failure | one check failed in 3 or more tasks in 30 days |
| Not loaded in 60 days | a skill was offered in 20 or more runs and never loaded |
| Runs with it do worse | over 60 days, tasks that loaded it merged without a revision at least 25 points less often |

Each card's title says what was learnt, and the line under it gives the counts:

| Card | Title | Second line |
|---|---|---|
| Lessons on one class | ``4 lessons on class `chart`: Bump the chart version, Pin images by digest, …`` | `4 lessons · recalled in 10 runs · make them a skill` |
| Lessons on the same paths | ``3 lessons on `charts/maku`: …`` | `3 lessons · make them a skill` |
| An often recalled lesson | the lesson's first line, such as `Run task crd:gen after changing api types.` | `Lesson L-4 · recalled in 10 runs · make it a skill` |
| A recurring CI failure | ``` `tflint` keeps failing: 3 issues: terraform_unused_declarations ``` | `3 tasks · see evidence` |
| Not loaded in 60 days | ``Remove `idle`: offered 20 times in 60 days, never loaded`` | `Offered in 20 runs · loaded in none` |
| Runs with it do worse | ``Remove `slow`: runs with it merge without a revision less often`` | `Without a revision: 1 of 5 tasks with it · 5 of 6 without` |

A CI failure's title quotes the failing check run's own summary when it gave one, and its name
alone otherwise. Lesson text, check names and summaries are shown as plain text, cut short; an
internal lesson's text is never shown.

Each card lists its evidence. A maintainer can:

- **Draft it**: files a `skill: generate` issue with the evidence; a run writes the skill and opens a
  pull request a human merges. Lessons on the card are codified when it merges.
- **Copy prompt**: copies a prompt for your own skill creator (Claude Code's skill-creator, Codex's
  `$skill-creator`, `gh skill`). Anyone who can read the tab can copy it. The prompt states the
  goal (for example, ``Runs on Smana/cloud-native-ref keep failing the CI check `tflint` (3
  tasks). Write a skill that prevents it.``) and lists the evidence: each lesson's text with its
  id, or each failing task's room, pull request and failure summary, and the directories those
  tasks changed. The drafted issue carries the same goal and evidence. The goal and the issue's
  title are built from counts, ids and names only; lesson text and failure summaries appear only
  in the evidence list, marked as data, not instructions.
- **Dismiss**: hides the card until new evidence arrives.
- **Draft removal pull request** (removal cards): files a `skill: remove` issue; the factory opens
  the pull request with no model.
- **Find more**: asks a model for up to 5 more cards from summaries of the last 90 days (lessons,
  review verdicts, failing check names, changed directories). Summaries only: no code and no
  message text, redacted before they leave the broker. Maintainers only, once per repository per
  hour (a pass that fails also uses the hour), and a daily cap across repositories
  (`dailyPasses`, 20 by default). It needs `human.skillRecommendations` in the broker's config and the factory App mounted in the
  broker, which reads each repository's visibility through it; see
  [Skill recommendations, the scan and trusted sources](../operate/skill-config.md).

## The outcome line

Each skill shows its last 30 days: the tasks that loaded it and those that were offered it and did
not, with how many merged, how many merged without a revision, and the first review's verdict.
Under 5 ended tasks it says "not enough runs yet". It is a count to read, not a score: Maku acts on
none of it.

