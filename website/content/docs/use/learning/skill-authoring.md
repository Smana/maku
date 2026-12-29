---
title: "Author, draft and recommend skills"
linkTitle: "Author & recommend"
weight: 30
diataxis: how-to
description: "Ask the factory to draft or remove a skill, adapt trusted sources, and act on Skills tab recommendations."
aliases:
  - /docs/use/request-a-skill/
  - /docs/use/skill-recommendations/
---

A maintainer can ask the factory to draft or remove a [run skill]({{< relref "/docs/use/learning/skills.md" >}}),
adapt trusted sources, or act on
recommendations from the **Skills** tab. Maku never edits an existing skill directly: update skills
in your repository as usual, or draft a new one below.

## Ask for a skill

File an issue titled `skills: <sentence>`, label it `factory/ready`, and start the body with the
request line:

```text
skill: generate How we add a release notes entry for a user-facing change
```

Follow
the request line with four sections: `## Goal` (the sentence), `## Requirements`, `## Scope`
(``Touches: `.agents/skills/<name>/` only.``) and `## Acceptance check`. You can file the same
issue from a recommendation card's **Draft it** button ([below](#recommended-skills)), or via hand-off
from the CLI or an MCP client — keep the `skill:` line first and include `## Scope` so hand-off does
not ask which files change.

The factory acts only on a maintainer's request. It runs one implementer in the `skill` class, which
inspects existing repository documentation and opens a pull request adding one directory under
`.agents/skills/`. The pull request body includes **Request**, **Already
documented**, and **Should load / should not load**.

A pull request comment checks every cited repository path and `task` or `make` target at the pull
request head (found or missing) and validates each written skill directory (whether it would be
offered, or which rule it breaks). Versions such as `vX.Y.Z`, and extensionless tokens whose first
segment is absent at the head, are not paths. This check informs and never blocks. Pull requests touching
`.agents/skills/` are always held for a maintainer (usually `skill_path`, though another hold such as
`no_policy_matched` can appear first). A skill is offered from the first run after merge once its
`SKILL.md` declares `maku-roles`.

The factory refuses invalid requests with a comment and removes `factory/ready`:

| Reason | Meaning |
|---|---|
| `skill_request_invalid` | First lines break the grammar: fix them and re-apply the label |
| `skill_request_not_maintainer` | Only a maintainer's request is acted on |
| `skill_source_untrusted` | `skill: import` names a repository or path outside `skills.trustedSources` |
| `skill_import_invalid` | Imported skill breaks Agent Skill limits or schema (frontmatter, file count, size, text or file type) |

## Import a skill from a trusted source {#import-a-trusted-source}

To copy a skill verbatim from a repository listed in `skills.trustedSources`, file an issue labelled
`factory/ready` starting with:

```text
skill: import anthropics/skills skills/terraform-lint@v1.2
roles: implementer reviewer
```

The ref may be given as `<path>@<ref>`, as a third token (`<path> <ref>`), or omitted to use the
trusted source's configured ref (or default branch). The factory verifies the source repository and
path against `skills.trustedSources`, confirms the repository is public, resolves the ref to an
exact 40-character commit SHA (never a floating branch), validates the skill directory against
Maku's Agent Skill limits, stamps `maku-roles` and `github-*` source pin metadata into `SKILL.md`
while leaving the body and sibling files unchanged, and opens a pull request adding
`.agents/skills/<name>/` with no model and no agent run. SkillSpector scans the pull request
automatically before a maintainer reviews and merges it. Maku refuses untrusted or private sources
and never overwrites an existing skill.

## Adapt a trusted source {#adapt-a-trusted-source}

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

## Recommended skills {#recommended-skills}

When the repository's history gives a reason, the **Skills** tab opens with **Recommended**: places
where a new skill would prevent repeated friction, or where an existing skill should be removed. With
no such evidence, the tab shows no cards. Recommendations never run as a background
AI job and never edit a repository on their own — a card suggests, and a human chooses whether to
draft, copy, or dismiss it.

### How recommendations work

![How recommendations work. Normal task runs; Broker PostgreSQL; 3 deterministic rules (up to 10 cards); Optional model pass (up to 5 cards, cached 30d); Recommended cards on Repositories → Skills; Draft it (issue → PR) · Copy prompt · Dismiss; Normal task runs to Broker PostgreSQL: CI failures, changed dirs, loads & outcomes; and 2 more](/images/diagrams/docs-use-learning-skill-authoring-how-recommendations-work.svg)

1. **Passive evidence collection (automatic, zero model cost):** As normal tasks run, the factory
   reports small redacted facts to the broker's PostgreSQL database — failing CI check names (with
   their one-line failure summary) and merged pull request directories — alongside `skills_pinned` /
   `skill_loaded` events and task merge outcomes the broker
   already records. No source code or chat transcript text is collected here.
2. **Deterministic rule cards (live on page load, zero model cost):** Whenever you open
   **Repositories → Skills**, the broker evaluates three fixed rules live against PostgreSQL — no cron
   job, no model key, and no extra configuration required. Up to 10 rule cards display at once,
   ordered by rule and evidence count.
3. **Optional `Find more` model pass (maintainer-triggered):** When an operator configures
   `human.skillRecommendations`, maintainers see a **Find more** button that sends a redacted 90-day
   summary (review verdicts, failing check names, and changed directories — never
   source code or message text) to the configured model route. The broker checks repository
   visibility via the factory App so non-public repositories use only the governed internal route.
   Each pass stores up to 5 extra cards for 30 days, capped at one pass per repository per hour
   (failed passes count) and a global UTC daily cap (`dailyPasses`, default 20); see
   [Operating run skills]({{< relref "/docs/operate/skills.md#recommendations-find-more" >}}).
4. **Dismissals and refresh:** Dismissing a card records its key and the exact evidence IDs shown in
   PostgreSQL. The card stays hidden unless *new* evidence arrives (for example, another task hits
   the same CI failure).

### Rule cards

| Card | Shown when | Title example & counts |
|---|---|---|
| A recurring CI failure | One check failed in 3+ tasks in 30 days | `tflint keeps failing: 3 issues: terraform_unused_declarations` · `3 tasks · see evidence` |
| Not loaded in 60 days | Offered in 20+ runs and never loaded | `Remove idle: offered 20 times in 60 days, never loaded` · `Offered in 20 runs · loaded in none` |
| Runs with it do worse | Over 60 days, tasks loading it merged without revision ≥ 25 points less often | `Remove slow: runs with it merge without a revision less often` · `Without a revision: 1 of 5 tasks with it · 5 of 6 without` |

Check names and failure summaries render as truncated plain text.

### Acting on a card

Each card lists its evidence and offers:

- **Draft it** (maintainers): files a `skill: generate` issue with the goal and evidence; the
  factory drafts the skill in a pull request.
- **Copy prompt** (anyone who can read the tab): copies a ready-to-use prompt for your own skill
  creator (Claude Code's skill-creator, Codex's `$skill-creator`, `gh skill`): the goal, then the
  evidence (each failing task's room, pull request and failure summary),
  marked as data rather than instructions.
- **Dismiss** (maintainers): hides the card from everyone on the repository for 90 days.
- **Draft removal pull request** (removal cards, maintainers): files a `skill: remove` issue; the
  factory opens the removal pull request with no model.
- **Find more** (maintainers, when `human.skillRecommendations` is configured): runs the on-demand
  90-day model pass described above.

### Maintainer suggestions in the bell {#maintainer-bell-suggestions}

When `human.recommendations.enabled` is on, maintainers can also fetch their skill recommendations
across all maintained repositories via `GET /api/advice/skills`. It reuses the same `skillrec` cards
from the Skills tab, adds commit-pinned `skill: import` drafts when a configured trusted source in
`skills.trustedSources` matches a recurring failing check or repository stack, and provides a
browser-only GitHub search link (for example, **Browse public Terraform skills on GitHub**) built
from sanitized stack names without running any server-side search or fetching external text.

## The outcome line {#the-outcome-line}

Each skill shows its last 30 days of ended public-room tasks (internal-class rooms are excluded):
tasks that loaded it versus those offered it that did not, counting how many merged, how many merged
without a revision, and the first review's verdict. Under 5 ended tasks it reads "not enough runs
yet". It is a count to read, not a score or cost: Maku does not act on it.
