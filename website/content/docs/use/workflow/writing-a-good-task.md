---
title: "4. Write a good task"
linkTitle: "4. Write a good task"
weight: 40
diataxis: how-to
description: "The elastic Default Spec (from bug fixes to multi-PR features), good and bad issues, how Slack, the web UI, and coding agents plan work, and what workflows and merge policies mean."
aliases:
  - /docs/guide/writing-a-good-task/
---

Write requests agents finish on the first try — from a small bug fix to a multi-PR feature — and know what can merge automatically.

Agents read only the issue; it is the whole brief. Whether you write it yourself, your coding agent compiles it, or the broker planner drafts it, verify it before filing.

## The template {#write-an-issue}

Maku uses one elastic **Default Spec**: three required sections for small fixes, plus three optional sections that scale the same format to larger features. Combined `# <title>\n\n<body>` must stay within **14 KiB** (matching factory admission).

| Section | Required | What goes in it |
|---|---|---|
| **Title** | Yes | One line, `<area>: <what changes>`, ≤ 256 chars (`docs: …`, `fix(scripts): …`, `intake: …`) |
| `## What is wrong`<br>`## Goal` | Yes | Defect: what you saw and where (file, line, command, output). Feature: why the capability is needed |
| `## What it should be`<br>`## Requirements` | Yes | Observable end state, not steps. RFC 2119 (`MUST`/`SHOULD`), EARS, or `Given/When/Then` welcome, never forced |
| `## Scope` | Optional | Advisory paths (`Touches:` and `Leave alone:` / `Out of scope:`), forwarded to both implementer and reviewer even on `standard` runs |
| `## Checklist` | Optional | Commit-sized steps inside **this single PR** (omit on tiny fixes) |
| `## Acceptance check` | Yes | Command that exits 0, or concrete observable result |
| `## Decisions` | Optional | Append-only settled choices (`D1 [g1]: …`, `A2 [g2]: …`) recorded during intake or scoper answers; never reopened |

Keep headings in order without duplicates. The acceptance check matters most: the implementer runs it before opening a pull request and the reviewer verifies it.

The scoper reads only the `## Acceptance check` heading: an inline `Acceptance check:` line does not count.

<div class="maku-note">
<strong>One task equals one independently CI-green PR targeting <code>main</code>.</strong> Default to one issue with commit-sized steps in <code>## Checklist</code>; split into <strong>2–20</strong> <code>dependsOn</code>-linked issues only when each slice compiles, passes CI, and merges on its own (<a href="../plans-and-splits/#whole-plans">whole plans</a>).
</div>

## Good and bad issues {#examples}

| Bad | Why it fails | Good |
|---|---|---|
| `fix the docs` | No defect, place, or end state | `docs: the logging page lists the wrong chart version` |
| “The test is flaky sometimes” | Nothing an agent can reproduce | “`test-storage-dashboard.py` finds no dashboard under `.claude/`” |
| “Clean up scripts and fix dead links” | Two unrelated tasks; first has no end | Two issues; second names the links |
| Five issues for one PR’s checklist | Intermediate slices fail CI alone | One issue with five items in `## Checklist` |
| Acceptance check: “it works” | Nothing to run or observe | “`python3 scripts/ci/tests/test-storage-dashboard.py` exits 0” |
| “Use a regex, then refactor the loop…” | Steps instead of an outcome | “SKIP matches paths relative to the repo root” |

Compare a minimal 3-section fix with a scoped feature in the same format:

{{< tabs >}}
{{< tab name="Small fix (3 sections)" >}}

```markdown
docs: the logging page lists the wrong chart version

## What is wrong
docs/observability/logs.md says 0.13.9.
The repository pins 0.13.10 (clusters/base/victoria-logs.yaml).

## What it should be
The page says 0.13.10, matching the pinned version.

## Acceptance check
- docs/observability/logs.md names 0.13.10.
- `grep -rn 0.13.9 docs/` finds nothing for this chart.
```

{{< /tab >}}
{{< tab name="Scoped feature (Default Spec)" >}}

```markdown
intake: support feature headings in default spec

## Goal
Let feature tasks use natural headings instead of bug framing.

## Requirements
- `sanitize.CheckDraft` MUST accept `## Goal` / `## Requirements`
  alongside bug headings.
- Optional `## Scope` and `## Checklist` MUST appear before
  `## Acceptance check`.

## Scope
Touches: internal/factory/sanitize/, internal/intake/
Leave alone: internal/store/

## Checklist
- [ ] Accept feature headings and optional sections in `CheckDraft`
- [ ] Add table-driven tests for order, duplicates, and 14 KiB cap

## Acceptance check
- `go test -race ./internal/factory/sanitize/...` exits 0.
- `go test -race ./internal/intake/...` exits 0.
```

{{< /tab >}}
{{< /tabs >}}

Paste exact errors, and set `## Scope` (`Touches:` / `Leave alone:`) whenever adjacent paths must stay untouched.

## Requests in Slack, the web UI, and your coding agent {#slack-requests}

Two intake paths converge on the same broker readiness gate and confirmation form:

![Requests in Slack, the web UI, and your coding agent. Slack, Web UI, or short /maku handoff; handoff({text}), broker planner · 0 repo reads; Spec file or multi-file feature (/maku handoff); Local coding agent, reads spec/repo · compiles 1–20 PRs; handoff({issues}), deterministic · $0 broker LLM; Broker readiness gate, schema · floor · 14 KiB · redaction; and 1 more](/images/diagrams/docs-use-workflow-writing-a-good-task-requests-in-slack-the-web-ui-and-your-coding-agent.svg)

- **Text path (`handoff({text})`):** used by Slack, the web UI’s **New task** form, and short `/maku handoff` requests. **It does not read the repository** — verify facts before confirming.
- **Draft path (`handoff({issues})`):** point `/maku handoff` at a local spec/plan (Superpowers, Spec Kit, OpenSpec, Kiro, RFC, or chat design) or multi-file feature; your coding agent compiles **1–20** Default Spec PR slices deterministically at **$0 broker LLM cost** (private-repo safe).

On the text path, open the file first so the planner has facts to copy rather than a guess:

{{< tabs >}}
{{< tab name="Verified facts (prefer)" >}}

```text
@maku docs/install.md, section "Download", links to maku-linux,
which 404s. It should link to maku-linux-amd64, the published asset.
The link resolves, and the link check passes.
```

{{< /tab >}}
{{< tab name="Unverified claim (avoid)" >}}

```text
@maku the install guide only shows Helm, it should cover Flux too
```

If the guide already has a Flux section, the planner still proposes an issue claiming it is missing.

{{< /tab >}}
{{< /tabs >}}

For a plan of **2–20** slices, confirming files every slice in dependency order (**Start all N** in the web UI), and each slice waits, marked `Waits for #N`, until the work it depends on is done ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}})).

Before you press **Confirm**, **Start**, or answer **File: yes**:

1. **Read every drafted issue.** Open the named files and verify every fact.
2. **Read the acceptance check.** Could you run it? Would it fail today?
3. **Check repository, slice boundaries, and workflow.** Each slice should merge independently.
4. **Revise before confirming.** Reply in Slack to re-plan in place, or ask your agent to adjust before confirming.

## Workflows and merge policies: what runs and what merges on its own {#classes}

Two choices stay separate: the **workflow** decides which roles run, and the **merge policy** decides who merges the pull request.

| Workflow label on the issue | Roles that run |
|---|---|
| *(none)* (`standard`, default) | Implementer (with stall detection), then reviewer |
| `workflow:quick` | Implementer alone, for mechanical fixes and scheduled runs |
| `workflow:careful` | Scoper, optional tester (when `testFirst` is set), implementer (with repo search and completion judge), then reviewer |

Every workflow (`quick`, `standard`, `careful`) runs the [declared checks]({{< relref "/docs/concepts/factory.md#sandbox-checks" >}}) in `.github/agent-checks.yaml`, follows the default branch's merged `AGENTS.md`, and makes the smallest change (listing extras under `## What was left out`).

The planner picks the workflow from the factory’s live catalogue, or a maintainer adds `workflow:quick` / `workflow:careful` before `factory/ready` (the issue’s first comment shows the workflow, stages, and cost). A failed run can step up once, and `plan-first` or `model:<alias>` changes how it runs ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md" >}})). Issues with `## Scope` usually stay on `standard`: `Touches` and `Leave alone` reach both implementer and reviewer without a scoper run.

When the PR opens, the merge gate matches its diff against the repository’s bound **merge policies**:

| Mode | Who merges |
|---|---|
| **live** | The merge bot, with no human, when every check holds |
| **shadow** | You; the gate records what it would have done |
| **unbound** | You; a normal pull request |

Maku ships five starter policies (`docs-links`, `deps-patch`, `deps-minor`, `docs`, `observability-rules`) in `shadow` mode, and teams can add custom `MergePolicy` objects. Most work lands in a policy you merge by design ([chapter 7]({{< relref "/docs/use/workflow/merging.md" >}}), [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}})). The workflow and its tier also set time and cost limits ([chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md#budgets" >}})).

To draft, import or remove a run skill, start the issue with `skill: generate`, `skill: import` or `skill: remove` ([Author, draft and recommend skills]({{< relref "/docs/use/learning/skill-authoring.md" >}})).

## When the issue is not enough {#not-enough}

On `workflow:careful`, a *scoper* reads the issue before anyone writes code:

- Settled `D<n>` / `A<n>` records in `## Decisions` are never reopened.
- If a GitHub issue names a spec or design file committed in the repository, the scoper reads it from the checkout and treats its decisions and scope boundaries as authoritative unless overridden.
- When something remains open, the scoper asks one question instead of guessing; a wide issue may come back with a split plan of up to 4 parts ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#scoper-question" >}})).

**Next:** [chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) shows how to follow a task as it runs, and how to steer it.
