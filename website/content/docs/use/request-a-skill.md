---
title: "Request a skill"
weight: 77
description: "Ask the factory to draft a repository skill from one sentence or from lessons, and review the pull request it opens."
diataxis: how-to
---

A maintainer can ask the factory to draft a [skill](skills.md) instead of writing it by hand.

## Ask for a skill

A maintainer asks for a skill in one sentence. On **Learning**, open **Skills** and choose **Request a
skill**, or file an issue and label it `factory/ready`. The issue's title is `skills: <sentence>`, and
its first lines are the request:

```text
skill: generate How we add a release notes entry for a user-facing change
lessons: L-3 L-7
```

The `lessons:` line is optional; see [Codify lessons into a skill](#codify-lessons-into-a-skill). The
rest of the body has three sections: `## Goal` (the sentence), `## Requirements` and
`## Acceptance check`. The UI button files this issue for you. When you sign in locally rather than
through your own GitHub account, the button opens GitHub's new-issue form pre-filled with the same
title and body, and you submit and label it there.

The factory acts only on a maintainer's request. It starts one implementer run in the `skill` class,
which reads what the repository already documents and opens a pull request adding one directory under
`.agents/skills/`. The pull request body has four sections: **Request**, **Lessons used**,
**Already documented** and **Should load / should not load**.

A comment on the pull request lists every repository path and `task` or `make` target the skill
cites, found or missing at the pull request's head, and a validation line for each skill directory
the pull request writes: whether the skill would be offered, or the rule it breaks. The check informs
and never blocks. A missing path is for the reviewer to judge.

The pull request is always held for a maintainer with reason `skill_path`: Maku never merges a change
to `.agents/skills/`. A skill is offered to runs from the first run after the merge, and only if its
`SKILL.md` has `maku-roles`.

From the CLI or an MCP client, hand off a drafted issue in the same shape.

The factory answers a request it will not act on with a comment and removes the label:

| Reason | Meaning |
|---|---|
| `skill_request_invalid` | The first lines break the grammar: fix them and label again |
| `skill_request_not_maintainer` | Only a maintainer's request is acted on |
| `skill_request_unsupported` | Only `skill: generate` is acted on in this version |

## Codify lessons into a skill

When several lessons describe one procedure, or a steering note has no room left, turn them into a
skill. On **Learning**, select up to eight active lessons and choose **Codify into a skill**, or add
the `lessons:` line to the request:

```text
skill: generate How to change a Helm chart safely
lessons: L-3 L-7
```

The run turns each named lesson into the skill's procedure. A stopped lesson, or an internal lesson
in a public repository's request, is left out and named in the brief. When the pull request merges,
each named lesson becomes `codified`, and its card links to the pull request. If the pull request
closes unmerged, the lessons stay active.
