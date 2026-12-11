# headlamp-crossplane-trace v0.1 implementation plan

**Spec:** [`docs/superpowers/specs/2026-12-09-headlamp-crossplane-trace-design.md`](../specs/2026-12-09-headlamp-crossplane-trace-design.md)
**Product repo:** `Smana/headlamp-crossplane-trace`
**Friction log:** [`docs/superpowers/reports/headlamp-crossplane-trace-friction.md`](../reports/headlamp-crossplane-trace-friction.md)

## Rules (from spec)

- **Words only (Q1):** After Day-0 onboarding, the owner never pushes a commit to `Smana/headlamp-crossplane-trace`. Every change arrives through a Maku task PR.
- **Strictly sequential (Q4):** File slice N+1 only after slice N merges.
- **One intake door per slice (Q3):** GitHub issue → `maku handoff` (MCP) → `maku start` (CLI) → Web UI New task → Slack.
- **At most 3 review rounds or 1 cancelled run per slice attempt (Q8).** Two failed attempts on the same slice stop the experiment for a post-mortem.

## Slices

| # | Slice | Intake door | Key deliverables | Acceptance / verification |
|---|---|---|---|---|
| 1 | Scaffold + CI + fixtures | Labelled GitHub issue (`factory/ready`) | Headlamp plugin template (`package.json`, `tsconfig.json`, ESLint, Vitest/Jest, Storybook), `.github/workflows/ci.yaml` (`tsc`, `lint`, `test`, `storybook-build`), `.github/agent-checks.yaml`, `mise.toml`, `AGENTS.md`, `fixtures/{healthy,failing-managed,missing-ref}.json`, updated `README.md` | CI green (`ci` check passes all four scripts); all three fixtures parse as valid JSON |
| 2 | `buildTrace` pure function + tests | `maku handoff` (MCP) | `src/trace/types.ts`, `src/trace/build.ts` (builds tree from Crossplane v2 `spec.crossplane.resourceRefs` + `ownerReferences`, marks missing objects as `missing`, unreadable as `not-readable`), unit tests against all three fixtures | `npm run tsc`, `npm run lint`, `npm run test` green; all three fixture trees verified |
| 3 | `rollup` pure function + tests | `maku start` (CLI) | `src/trace/rollup.ts` (computes node status from `Ready`/`Synced` conditions + Warning events; returns deepest failing leaf + reason), unit tests against all three fixtures | `failing-managed.json` identifies failing `Deployment` leaf + reason; `healthy.json` reports no failing leaf; `missing-ref.json` identifies missing `HTTPRoute` |
| 4 | XR list + Trace page + Storybook stories | Web UI New task | `src/xr/list.tsx` ("Crossplane" sidebar entry, failing-first table, runtime XRD discovery), `src/trace/page.tsx` (expanded failing path, leaf reason banner), Storybook stories for all three fixtures | `npm run storybook-build` green; sandbox browser verification screenshots of both views for all three fixtures in the room |
| 5 | Headlamp map source | Slack | `src/map/source.ts` (`registerMapSource` feeding `buildTrace` + `rollup` nodes/edges/statuses), tests and/or Storybook story | Tests verify nodes, edges, and statuses for all three fixtures; CI green |

## Showcase Maku Capabilities (Post-Slice 1 / Alongside Slices 2–5)

Make `Smana/headlamp-crossplane-trace` a full-spectrum Maku showcase repository:

- **Run Skill (`.agents/skills/`):** Trigger Maku's `skill: generate` workflow to draft a `headlamp-crossplane-v2` run skill (Headlamp plugin conventions, Crossplane v2 `spec.crossplane.resourceRefs`, Storybook verification), scanned by SkillSpector (`maku/skill-scan`) and loaded on demand in Slices 2–5.
- **Repository Lessons:** Teach a concrete repository lesson (`maku learning teach` / `/factory remember`) and observe recall + `Agent-Lessons` PR provenance on subsequent slices.
- **Upkeep Routine:** Bind a starter routine (e.g. `docs-drift` or `dead-links`) on `Repository/headlamp-crossplane-trace` and trigger a live routine run.
- **Merge Policy:** Exercise shadow decisions across slices and promote a safe policy (e.g. `docs-links` / `docs`) to `live` once eligible.

## Post-v0.1 Live Proof (Verdict Criterion 3)

Package the merged plugin (`npm run build` / Headlamp plugin package), load it into Headlamp on `gcp-0`, and trace a real failing Crossplane v2 composite resource.
