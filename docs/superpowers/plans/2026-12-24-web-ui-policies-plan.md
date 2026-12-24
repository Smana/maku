# Web UI Policies Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Every task below is already built and committed; review or rebase the commits rather than writing them again.

**Goal:** The Policies pages answer "what is closest to going live, and what do I do next?" first, and nothing is typed from one page into another.

**Architecture:** The index absorbs the Evidence tab. A repository's page has three tabs with their own addresses. The page reads the same routes as before; one read-only Go addition lets an approval rule start from its decision. `settings.ts` loses the index and the repository page to two new files.

**Tech Stack:** TypeScript with no framework, one CSS file, esbuild, vitest with jsdom; Go (stdlib `testing`) for `internal/factory/policyview`.

**Spec:** [Web UI: Policies](../specs/2026-12-24-web-ui-policies-design.md), of the [web UI improvements](../specs/2026-12-24-web-ui-improvements-design.md) programme.

## Global Constraints

- No change to what a policy means, to the gate, or to who may approve, merge, promote or save. The broker checks every act again.
- No framework and no new runtime dependency. Text enters the page as text, never as HTML.
- `web/DESIGN.md` is the authority; a task that changes one of its rules edits it.
- Only one web pull request merges at a time. The built bundle is in the last commit of each pull request, so `test/assets.test.ts` fails on the commits before it. After a rebase, build again and replace that commit.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

Built in a scratch clone on top of the trust-and-layout and shared-parts work.

| Checked | Result |
|---|---|
| `npx tsc --noEmit` and `npx vitest run` at each tip | Clean; 2472 passed at `policies-pages`, 2482 at `policies-memory`, 9 skipped |
| `task lint`, `hack/{docs,names,vocabulary,claims}.sh` at each tip | Pass, no file left changed |
| `go test ./internal/humanapi/...` at each tip | Pass |
| `go test` on `internal/factory/{policyview,api,mergepolicy}`, and the reconciler's grant, snapshot and approval tests, at `policies-memory` | Pass |
| Index, old Evidence address, the three repository tabs, Approval memory and a policy's page in Chromium at 320, 390, 768, 1024 and 1440 px, offline fixtures | No sideways scroll; also with every row and fold of the index and the Policies tab open |
| Dark theme | Index and Policies tab looked at, at 1024 px |

Not run: `task check` as a whole, the reconciler's full suite, envtest and testcontainers suites, a screen reader, and anything against a live install.

## Pull requests

| # | Branch | Title | Tasks | Requirements |
|---|---|---|---|---|
| 1 | `policies-pages` | feat(web): one Policies page per repository, closest to going live first | 1 to 7 | P1 to P11 |
| 2 | `policies-memory`, on top of 1 | feat(web): start an approval rule from its decision | 8 to 11 | P12 to P15 |

| Requirement | Task | | Requirement | Task |
|---|---|---|---|---|
| P1, P2, P3, P4 | 1 (docs also 6) | | P10 | 4 |
| P5, P6, P11 | 2 | | P9 | 5 |
| P7, P8 | 3 | | P12, P13, P14 | 8, 9 |
| | | | P15 | 10 |

## Task 1: the index absorbs Evidence (`44fa20f3`)

- [x] **Goal:** one row per repository, closest to going live first, unreadable last; a row opens to its policies; filters in the address; `/policies/evidence` leads to `/policies` with its query.
- **Files:** create `web/src/{policies-index,policy-progress}.ts`; modify `settings.ts`, `decisions.ts`, `class-card.ts`, docs, `DESIGN.md`; remove the two Evidence screenshots.
- **Interfaces:** `mountIndex(app, get, theme)`, `closestFirst(report)`, `closest(report)`, `compareRepositories(a, b)`, `nextStep(report, class, eligible?)`, `decisionCounts(recent)`.
- **Tests:** `policy-progress.test.ts` (order, ties by name, nothing counted), `policies-index.test.ts` (unreadable repository last, folded policies, filters, rows fill in alone).

## Task 2: three tabs per repository (`fac91cd3`)

- [x] **Goal:** Policies, Decisions (`?tab=decisions`), Edit (`?tab=edit`); `#class-<name>` opens that policy and focuses it once drawn; problems only as chips; Edit says first how saving works.
- **Files:** create `web/src/repository-page.ts`; modify `settings-api.ts`, `settings.ts`, `class-card.ts`, `binding-editor.ts`.
- **Interfaces:** `repositoryPage(app, repository, get, theme)`, `repositoryHref(repository, tab)`, `tabOf(search, hash)`, `conditionWords(...)` returning `{type, word, tone, message}`.
- **Tests:** `repository-page.test.ts`: each old address, back and forward, healthy and unhealthy conditions, missing readiness.

## Task 3: a policy is one row (`a77114a8`)

- [x] **Goal:** name, mode, what it merges, progress and next step in one row that opens; workflows, protected paths, modes and guardrails once per repository, folded; commands name the repository and have Copy.
- **Files:** create `web/src/commands.ts`; modify `class-card.ts`, `repository-page.ts`, `promote-blockers.ts`, `settings-api.ts`, `policy-page.ts`.
- **Interfaces:** `commandText(text, cls, tag)`, `workflowLines(catalogue)`, `stepNode(step)`, `BlockerRules.repository` and `.policy`.
- **Tests:** `commands.test.ts`; `repository-page.test.ts` "what holds for every policy", "the policies' order"; `class-card.test.ts` "is one row, closed".

## Task 4: a redraw keeps what the reader opened or wrote (`7715484c`)

- [x] **Goal:** only a row whose policy changed is redrawn, with its folds, focus and last answer; a row with a question open waits; every answer appears in its own row.
- **Files:** `class-card.ts`, `repository-page.ts`.
- **Interfaces:** `CardContext.refresh(cls)` replaces `say`, `reload` and `main`; `proposalBox(proposal, command, held)`.
- **Tests:** `repository-page.test.ts` "a redraw", five cases.

## Task 5: one row per pull request (`bba516ef`)

- [x] **Goal:** the latest outcome, the others folded, ten at a time; "none" without a link; "1 file".
- **Files:** `decisions.ts`, docs.
- **Interfaces:** `byPullRequest(decisions)` returning `{latest, others}[]`.
- **Tests:** `decisions.test.ts`: several decisions on one pull request, approved after waiting, two at the same moment, paging.

## Task 6: vocabulary and docs (`59840077`, `57caff00`)

- [x] **Goal:** the new files obey the policy vocabulary; no reader page names an Evidence tab.

## Task 7: bundle (`0918f086`)

- [x] Rebuild after any rebase: `npm run build` in `web/`.

## Task 8: the decision names the files that waited (`6ce15bcf`)

- [x] **Goal:** the timeline carries `resolved`, the hash a rule binds to, and `approvalFiles` on the newest decision that waited for an approval. Read only. Left out when unread, or when the policy changed since.
- **Files:** create `internal/factory/policyview/approval.go`; modify `timeline.go`, `recent.go`, `service.go`; export `reconciler.SnapshotHash`; `reference/api.md`.
- **Tests:** `TestTheTimelineNamesTheFilesAnApprovalWaitedOn`: open, merged, unreadable diff, changed policy, another reason, a repository's own file.

## Task 9: a rule starts from a decision (`3ecba4e6`)

- [x] **Goal:** the tab lists rules and the decisions a rule can start from; a link opens the form filled in; without a live policy it says so and names the closest.
- **Files:** create `web/src/{rule-starts,limiter}.ts`; modify `approval-memory.ts`, `decisions.ts`, `settings.ts`, docs, `DESIGN.md`.
- **Interfaces:** `gatherStarts(get)`, `startsView(starts, rules)`, `ruleStart(group, live)`; `ruleOffered` now also takes `reason`.
- **Tests:** `approval-memory.test.ts` "where a rule starts", "the form a decision opens".

## Task 10: the guide (`45de9a60`)

- [x] **Goal:** each step's heading takes the focus; Back and Close at every step; fields named as the editor names them.
- **Files:** `policy-guide.ts`, `policy-page.ts`.
- **Tests:** `policy-guide.test.ts`, `policy-page.test.ts` "opens the guide on its heading".

## Task 11: bundle (`2519fbfc`)

- [x] As Task 7.

## Limits and follow-ups

- The decisions route lists merged pull requests only. One still open offers its rule from its room or its timeline, not from the Approval memory list.
- A drill command shows `owner/name#PR`: the page cannot know which pull request to drill.
- The room offers "Create approval rule" to every task a live policy left waiting, whatever the reason. The form then says that the files are not known.
- The documentation screenshots of the Policies pages show the old layout. They come from a live capture, to retake after the release.
