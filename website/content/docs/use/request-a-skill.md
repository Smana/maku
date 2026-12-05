---
title: "Request a skill"
weight: 77
description: "Ask the factory to draft a repository skill from one sentence or from lessons, and review the pull request it opens."
diataxis: how-to
---

A maintainer can ask the factory to draft a [skill](skills.md) instead of writing it by hand.

## Ask for a skill

A maintainer asks for a skill in one sentence: file an issue and label it `factory/ready`. The
issue's title is `skills: <sentence>`, and its first lines are the request:

```text
skill: generate How we add a release notes entry for a user-facing change
lessons: L-3 L-7
```

The `lessons:` line is optional; see [Codify lessons into a skill](#codify-lessons-into-a-skill). The
rest of the body has four sections: `## Goal` (the sentence), `## Requirements`, `## Scope`
(``Touches: `.agents/skills/<name>/` only.``) and `## Acceptance check`. You can also file the same
issue through the hand-off, from the CLI or an MCP client.

Maku does not edit skills: write them in the repository with any skill creator, or file the request
above. From the Skills tab, use a recommendation's **Draft it**: it files the same issue for you.

The factory acts only on a maintainer's request. It starts one implementer run in the `skill` class,
which reads what the repository already documents and opens a pull request adding one directory under
`.agents/skills/`. The pull request body has four sections: **Request**, **Lessons used**,
**Already documented** and **Should load / should not load**.

A comment on the pull request lists every repository path and `task` or `make` target the skill
cites, found or missing at the pull request's head, and a validation line for each skill directory
the pull request writes: whether the skill would be offered, or the rule it breaks. The check informs
and never blocks. A missing path is for the reviewer to judge.

The pull request is always held for a maintainer: Maku never merges a change to `.agents/skills/`.
The hold's reason is usually `skill_path`, but another hold reason, such as `no_policy_matched`, can
show instead. A skill is offered to runs from the first run after the merge, and only if its
`SKILL.md` has `maku-roles`.

In the hand-off, keep the `skill:` line first and the `## Scope` section. Without a scope, the hand-off asks which files the change touches.
The answer goes below the request lines, so the issue is still a skill request.

The factory answers a request it will not act on with a comment and removes the label:

| Reason | Meaning |
|---|---|
| `skill_request_invalid` | The first lines break the grammar: fix them and label again |
| `skill_request_not_maintainer` | Only a maintainer's request is acted on |
| `skill_request_unsupported` | Only `skill: generate` and `skill: remove` are acted on; `skill: import` is not on yet |

## Remove a skill

```text
skill: remove release-notes
```

The factory opens a pull request deleting `.agents/skills/release-notes/`: no run and no model. It is
held for a maintainer like any change to `.agents/skills/`. The Skills tab's removal cards file this
request for you.

## Adapt a trusted source

When the factory's `skills.trustedSources` lists public repositories, a drafting run is shown their
skills (names and descriptions, at a pinned commit) and may adapt one. The pull request body then has
a fifth section, `## Source`, reading `Adapted from <repo>@<sha>/<path>` or `No match: <why>`. A
source that is private, or whose visibility could not be read, is never shown. See
[trusted sources](../operate/skill-config.md).

## Codify lessons into a skill

When several lessons describe one procedure, or a steering note has no room left, turn them into a
skill. Add a `lessons:` line, naming up to eight active lessons, to the request:

```text
skill: generate How to change a Helm chart safely
lessons: L-3 L-7
```

The run turns each named lesson into the skill's procedure. A stopped lesson, or an internal lesson
in a public repository's request, is left out and named in the brief. When the pull request merges,
each named lesson becomes `codified`, and its card links to the pull request. If the pull request
closes unmerged, the lessons stay active.
