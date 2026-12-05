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

Each card lists its evidence. A maintainer can:

- **Draft it**: files a `skill: generate` issue with the evidence; a run writes the skill and opens a
  pull request a human merges. Lessons on the card are codified when it merges.
- **Copy prompt**: copies a prompt for your own skill creator (Claude Code's skill-creator, Codex's
  `$skill-creator`, `gh skill`). Anyone who can read the tab can copy it.
- **Dismiss**: hides the card until new evidence arrives.
- **Draft removal pull request** (removal cards): files a `skill: remove` issue; the factory opens
  the pull request with no model.
- **Find more**: asks a model for up to 5 more cards from summaries of the last 90 days (lessons,
  review verdicts, failing check names, changed directories). Summaries only: no code and no
  message text, redacted before they leave the broker. Maintainers only, once per repository per
  hour (a pass that fails also uses the hour), and a daily cap across repositories
  (`dailyPasses`, 20 by default). It needs `human.skillRecommendations` in the broker's config; see
  [Skill recommendations, the scan and trusted sources](../operate/skill-config.md).

## The outcome line

Each skill shows its last 30 days: the tasks that loaded it and those that were offered it and did
not, with how many merged, how many merged without a revision, and the first review's verdict.
Under 5 ended tasks it says "not enough runs yet". It is a count to read, not a score: Maku acts on
none of it.

