# Web UI 5: policies

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md), decision U4. **Plan:** [plan](../plans/2026-12-24-web-ui-policies-plan.md).

**Goal:** answer three questions in three places: what may merge alone, what was decided, and how to change it.

## Index

| # | Requirement |
|---|---|
| P1 | One row per repository: live and shadow counts, merges on its own, merges after approval, and the next step of the policy closest to going live. Closest first; unreadable repositories last |
| P2 | It absorbs Evidence. A row opens to its policies: agreed (bar and "4 of 20"), wrong calls, drill, next step. Policies with nothing counted fold as "No evidence yet (10)" |
| P3 | Filters: All, Eligible, Shadow, Live, and search, kept in the address. Rows fill in one by one; a slow repository blocks nothing |
| P4 | `/policies/evidence` leads to `/policies` with its query kept. The Evidence tab is gone |

## Repository page

| # | Requirement |
|---|---|
| P5 | Three tabs with their own addresses: **Policies**, **Decisions** (`?tab=decisions`), **Edit** (`?tab=edit`). `#class-<name>` opens Policies, then scrolls to and focuses that card once it is drawn |
| P6 | Healthy conditions read "Connected and valid". Only problems get their own chip, in words. A missing readiness fact names who can see it |
| P7 | A policy is one row: sentence, mode, progress, next step. Details open below. The workflow lines and the protected paths show once per repository, folded with their count |
| P8 | Commands show as code with the real repository name and a Copy button |
| P9 | Decisions: one row per pull request with its latest outcome, history folded, 10 at a time. No link for "none". "1 file", not "1 files" |
| P10 | A redraw never closes an open row or drops a half-written exception. Promotion, exception and refusal results appear in their own row. The exception form has labels and Cancel |
| P11 | Edit holds the bindings editor and says first whether saving opens a pull request or gives YAML to commit |

## Approval memory

| # | Requirement |
|---|---|
| P12 | The tab lists saved rules. A new rule starts from an eligible decision and arrives filled in: nothing is typed from another page |
| P13 | With no live policy: "No live policy yet, so nothing can be remembered", and the policy closest to going live. With a live policy and no rule: what a rule does and where one starts |
| P14 | A direct link with parameters still opens the form, prefilled |

## Policy pages

| # | Requirement |
|---|---|
| P15 | "Guide me" focuses each step's heading, has Close, and names its fields as the page does |

## Notes

- No change to what a policy means, to the gate, or to who may do what. The broker's checks stay the authority.
- The index reads the same `?summary=1` route per repository, four at a time.
- Docs that name the Evidence tab change in the same pull request.

## Tests

- P1, P2: ordering with ties, unreadable repositories and policies with no evidence.
- P5: each old address, `#class-…` and `/policies/evidence` included, reaches the right place.
- P9: several decisions on one pull request, approved after waiting.
