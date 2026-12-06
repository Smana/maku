---
title: "Author, draft and recommend skills"
linkTitle: "Author & recommend"
weight: 30
diataxis: how-to
description: "Ask the factory to draft or remove a skill, codify lessons into a skill, adapt trusted sources, and act on Skills tab recommendations."
aliases:
  - /docs/use/request-a-skill/
  - /docs/use/skill-recommendations/
---

A maintainer can ask the factory to draft or remove a [run skill]({{< relref "/docs/use/learning/skills.md" >}}),
turn [repository lessons]({{< relref "/docs/use/learning/lessons.md" >}}) into a skill, or act on
recommendations from the **Skills** tab. Maku never edits an existing skill directly: update skills
in your repository as usual, or draft a new one below.

## Ask for a skill

File an issue titled `skills: <sentence>`, label it `factory/ready`, and start the body with the
request lines:

```text
skill: generate How we add a release notes entry for a user-facing change
lessons: L-3 L-7
```

The `lessons:` line is optional ([Codify lessons into a skill](#codify-lessons-into-a-skill)). Follow
the request lines with four sections: `## Goal` (the sentence), `## Requirements`, `## Scope`
(``Touches: `.agents/skills/<name>/` only.``) and `## Acceptance check`. You can file the same
issue from a recommendation card's **Draft it** button ([below](#recommended-skills)), or via hand-off
from the CLI or an MCP client — keep the `skill:` line first and include `## Scope` so hand-off does
not ask which files change.

The factory acts only on a maintainer's request. It runs one implementer in the `skill` class, which
inspects existing repository documentation and opens a pull request adding one directory under
`.agents/skills/`. The pull request body includes **Request**, **Lessons used**, **Already
documented**, and **Should load / should not load**.

A pull request comment checks every cited repository path and `task` or `make` target at the pull
request head (found or missing) and validates each written skill directory (whether it would be
offered, or which rule it breaks). This check informs and never blocks. Pull requests touching
`.agents/skills/` are always held for a maintainer (usually `skill_path`, though another hold such as
`no_policy_matched` can appear first). A skill is offered from the first run after merge once its
`SKILL.md` declares `maku-roles`.

The factory refuses invalid requests with a comment and removes `factory/ready`:

| Reason | Meaning |
|---|---|
| `skill_request_invalid` | First lines break the grammar: fix them and re-apply the label |
| `skill_request_not_maintainer` | Only a maintainer's request is acted on |
| `skill_request_unsupported` | Only `skill: generate` and `skill: remove` are supported |

## Codify lessons into a skill

When several [repository lessons]({{< relref "/docs/use/learning/lessons.md" >}}) describe one
procedure, or a steering note is full, name up to eight active lessons on the optional `lessons:`
line (for example, `lessons: L-3 L-7`) of a `skill: generate` request. The drafting run turns those
lessons into the skill's procedure. Stopped lessons — and internal lessons in a public repository's
request — are omitted and noted in the brief. When the pull request merges, each named lesson becomes
`codified` with a link to the pull request; if closed unmerged, the lessons stay active.

## Adapt a trusted source

When the factory's `skills.trustedSources` lists public repositories, a drafting run sees their
skills (names and descriptions at a pinned commit) and may adapt one. The pull request body then
adds a `## Source` section reading `Adapted from <repo>@<sha>/<path>` or `No match: <why>`. Private
repositories, or sources whose visibility cannot be verified, are never shown; see
[Operating run skills]({{< relref "/docs/operate/skills.md#trusted-sources" >}}).

## Remove a skill

```text
skill: remove release-notes
```

The factory opens a pull request deleting `.agents/skills/release-notes/` directly — no run and no
model — and holds it for a maintainer like any change to `.agents/skills/`. Removal cards on the
Skills tab file this request for you.

## Recommended skills

The **Skills** tab opens with **Recommended**: places where a skill would help or where an existing
skill should be removed, computed from repository history.

| Card | Shown when | Title example & counts |
|---|---|---|
| Lessons on one class | 3+ active lessons share a class | `4 lessons on class chart: Bump the chart version, …` · `4 lessons · recalled in 10 runs · make them a skill` |
| Lessons on the same paths | 3+ active lessons cover overlapping paths | `3 lessons on charts/maku: …` · `3 lessons · make them a skill` |
| An often recalled lesson | A lesson was recalled in 10+ runs | `Run task crd:gen after changing api types.` · `Lesson L-4 · recalled in 10 runs · make it a skill` |
| A recurring CI failure | One check failed in 3+ tasks in 30 days | `tflint keeps failing: 3 issues: terraform_unused_declarations` · `3 tasks · see evidence` |
| Not loaded in 60 days | Offered in 20+ runs and never loaded | `Remove idle: offered 20 times in 60 days, never loaded` · `Offered in 20 runs · loaded in none` |
| Runs with it do worse | Over 60 days, tasks loading it merged without revision ≥ 25 points less often | `Remove slow: runs with it merge without a revision less often` · `Without a revision: 1 of 5 tasks with it · 5 of 6 without` |

A CI failure card quotes the failing check run's one-line summary when present, or the check name
alone. Lesson text, check names and summaries render as truncated plain text; an internal lesson's
text is never shown.

Each card lists its evidence and offers:

- **Draft it** (maintainers): files a `skill: generate` issue with the goal and evidence; merging
  the resulting pull request codifies any lessons named on the card.
- **Copy prompt** (anyone who can read the tab): copies a ready-to-use prompt for your own skill
  creator (Claude Code's skill-creator, Codex's `$skill-creator`, `gh skill`). The prompt states the
  goal (for example, ``Runs on owner/repo keep failing the CI check `tflint` (3 tasks). Write a skill
  that prevents it.``) and lists the evidence — each lesson's id and text, or each failing task's
  room, pull request, failure summary and changed directories. Goals and titles use counts, ids and
  names only; lesson text and failure summaries stay in the evidence block, marked as data rather
  than instructions.
- **Dismiss**: hides the card until new evidence arrives.
- **Draft removal pull request** (removal cards, maintainers): files a `skill: remove` issue; the
  factory opens the removal pull request with no model.
- **Find more** (maintainers): asks a model for up to 5 additional cards from redacted 90-day
  summaries (lessons, review verdicts, failing check names, changed directories — no code or message
  text). Rate-limited to once per repository per hour (failed passes count) plus a global UTC daily
  cap (`dailyPasses`, default 20). Requires `human.skillRecommendations` and the factory App on the
  broker for visibility checks; see
  [Operating run skills]({{< relref "/docs/operate/skills.md#recommendations-find-more" >}}).

## The outcome line

Each skill shows its last 30 days of ended public-room tasks (internal-class rooms are excluded):
tasks that loaded it versus those offered it that did not, counting how many merged, how many merged
without a revision, and the first review's verdict. Under 5 ended tasks it reads "not enough runs
yet". It is a count to read, not a score or cost: Maku does not act on it.
