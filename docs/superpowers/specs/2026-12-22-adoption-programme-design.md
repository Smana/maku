# Adoption programme: design

**Status:** design; decisions A1 to A15 settled with the owner in a grilling on 2026-12-22 (A*n* is
question Q*n* of that session). **Scope:** what Maku does between now and 31 March 2027 to get its first
outside users, in what order, and what stops meanwhile. Each piece of work has its own spec and plan;
this one holds the decisions they share. **Source:**
[positioning and adoption report](../reports/2026-12-22-positioning-and-adoption.md).

Facts are as of `0249a9b3` (v0.65.0), 2026-12-22.

## Conclusion first

Nobody outside the project has opened an issue or a pull request, and the evaluator's first question,
"why this and not Optio, Kora, Kelos, Hive or Copilot?", has no page. The programme answers that
question honestly, builds a public record behind the headline, removes what makes a newcomer stumble,
and closes the largest product gap: the coding agents people already use.

```mermaid
flowchart LR
  trust["Public trust<br/>score, signing, community files"] --> invite
  page["Headline and<br/>Compare page"] --> invite
  record["Maku on Maku<br/>and the public record"] --> page
  rename["Finish the rename"] --> invite
  demo["Demo with a<br/>dollar cap"] --> invite
  invite{{"Invite outsiders"}} --> three["3 outside projects"]
  codex["Codex, then<br/>Claude Code opt-in"] --> three
  record --> talk["Devoxx France"]
```

## Decisions

| # | Question | Decision |
|---|---|---|
| A1 | What adoption means for the next three months | An open-source community: 3 outside projects running Maku, outside contributors, a second maintainer. It keeps a CNCF Sandbox application possible from 29 March 2027 |
| A2 | Who it is for | The cloud-native community as a whole first, then platform engineers, then all developers. No single niche is targeted |
| A3 | What leads | The software-factory line stays, reworded to carry the difference |
| A4 | The wording | "The open-source software factory for Kubernetes, where agents earn the right to merge." It needs published results behind it |
| A5 | Maku on its own repository | Yes, small changes first: documentation, dead links, small bugs. Policies start in shadow. Merge gate, token and budget code stays human-only |
| A6 | Who is on the comparison page | A main table with Optio, Kelos, Kora and Hive; a short second table for hosted products |
| A7 | What Maku loses on | Shown, with a "choose X if" line per rival |
| A8 | Evidence for a cell | Linked to the rival's own docs at a pinned commit, dated, "not found in their docs" when unknown, corrections invited, rechecked monthly |
| A9 | Where the page lives | New page `/docs/concepts/compare/`. The current Alternatives page becomes "Design choices by layer"; its links keep working |
| A10 | Coding agents | Codex first, then Claude Code as an opt-in, with the decision record amended. Open source stays the default |
| A11 | Talks | Devoxx France only. Not Rejekts, not Cloud Native Days France |
| A12 | What stops | Finish the cloud capabilities and ongoing cloud security work in progress, then no new capability area until 31 March |
| A13 | The one thing a stranger is asked to do | The laptop demo, with a dollar cap. The pilot call moves to the docs |
| A14 | The rename | Charts and the repository file. Labels and comment commands keep `factory/`. Trademark check before Devoxx |
| A15 | Defaults accepted with the rest | Fix the public security score, add community files and Discussions, cookie-free analytics, correct repository topics, a monthly stable release |

### What A12 covers

| Continues | Waits until 31 March, or an adopter's request |
|---|---|
| External capabilities and ongoing cloud security work in progress, until shipped | Matrix, Forgejo, multi-repository execution |
| Bug fixes, security fixes, dependency updates | Any new top-level concept, CRD or page in the web UI |
| The six pieces below | |

A request from an outside user outranks this table.

## The six pieces

| Order | Piece | Spec | Plan | Why here |
|---|---|---|---|---|
| 1 | Public trust | [`public-trust`](2026-12-22-public-trust-design.md) | [plan](../plans/2026-12-22-public-trust-plan.md) | Small, and a security-minded visitor checks it first |
| 2 | Maku on Maku, and the public record | [`maku-on-maku`](2026-12-22-maku-on-maku-design.md) | [plan](../plans/2026-12-22-maku-on-maku-plan.md) | The headline may not ship without it (A4). The record takes elapsed time, so it starts early |
| 3 | Headline and Compare page | [`positioning-and-compare`](2026-12-22-positioning-and-compare-design.md) | [plan](../plans/2026-12-22-positioning-and-compare-plan.md) | Needs the first version of the record |
| 4 | Demo with a dollar cap | [`demo-dollar-cap`](2026-12-22-demo-dollar-cap-design.md) | [plan](../plans/2026-12-22-demo-dollar-cap-plan.md) | Must land before anyone is invited to run it |
| 5 | Finish the rename | [`finish-rename`](2026-12-22-finish-rename-design.md) | [plan](../plans/2026-12-22-finish-rename-plan.md) | Free today, breaking for every user after the first |
| 6 | Codex, then Claude Code | [`codex-and-claude-code-harness`](2026-12-22-codex-and-claude-code-harness-design.md) | [Codex](../plans/2026-12-22-codex-harness-plan.md), [Claude Code](../plans/2026-12-22-claude-code-harness-plan.md) | The largest gap on the Compare page; independent of the rest |

**One change goes before all of them:** PR 1 of piece 5, `fix/protect-both-policy-files`. It makes the merge gate hold the
repository file for a person by itself. Today that rests on `protectedFiles`, as the configuration reference says: a
`Repository` binding has it by default, a class written in the factory's config file must set it. The change stands alone.

**Files several pieces edit.** Land them one at a time, in the order above, and rebase the next one:

| File | Pieces |
|---|---|
| `taskfile.yaml` | all six |
| `README.md` | 1, 3, 4, 5, 6 |
| `.github/workflows/release.yaml` | 1, 5, 6 |
| `website/content/docs/operate/upgrading.md` | 1, 3, 5, 6 |
| `CONTRIBUTING.md` | 1, 3, 5 |
| `images/maku-harness/` | 1, 6 |

Piece 5 moves whole directories, so nothing else should be open under `charts/` while its PRs 4 and 5 are.

## Dates that others set

| Date | What |
|---|---|
| 10 January 2027 | Devoxx France call for papers closes ([devoxxfr2027.cfp.dev](https://devoxxfr2027.cfp.dev)); notifications from early February |
| 29 March 2027 | The repository is six months old, the CNCF Sandbox minimum |
| 7 to 9 April 2027 | Devoxx France, Paris. Its 2027 theme is "L'Humain dans la boucle", the human in the loop |

## Devoxx proposal

The owner writes and submits it; nothing in this programme submits anything. What the proposal can rely
on, all public:

- **Angle:** which merges people may hand to agents, how an agent earns that, and what it costs. It is
  the conference theme, told through a running system.
- **Format to propose:** Tools-in-Action, 30 minutes, or Conférence, 45 minutes. In 2026 the committee
  chose 114 of 684 Conférence proposals. About three quarters of the talks are in French.
- **Numbers:** the public record of piece 2, whatever it says on the day. Not a projection.

## Measures on 31 March 2027

| Measure | 22 December | Target |
|---|---|---|
| Outside people who finished the demo and said so | 0 | 10 |
| Outside issues or pull requests | 0 | 10 |
| Projects in `ADOPTERS.md` | file absent | 3 |
| Active maintainers | 1 | 2 |
| OpenSSF Scorecard | 6.1 | 8 or more |
| Merged pull requests written by Maku in its own repository | 0 | 20 |
| Public record | none | updated monthly |
| The judge, reviewed from real use (WG10 of the [workflow guarantees](2026-12-23-workflow-guarantees-design.md)) | On 23 December: 6 tasks started in `careful`, none merged | A decision that day: keep, change or remove it |

The targets are judgement; no benchmark exists for this niche. Traffic figures come from owner-only
GitHub data and never enter this public repository.

**The review of the judge, on 31 March 2027: keep, change or remove it.** It runs in `careful` only. Read the public record's table by
workflow, and the `judge` line of `maku stages` for what it cost and changed. The table counts a task under
the workflow it started in. On 23 December, 145 ended tasks had started in `standard`: 87 merged, and 36 stepped up to
`careful` after a failure, 21 of those merged. Only 6 had started in `careful`, and none merged. That is far too few to
compare the two, and a step-up is not a fair test of `careful` either, so the table cannot say what the judge is worth.

**If it does not work:** fewer than three outsiders finishing the demo by the end of February, with the
page live, means the entry cost is the problem. The next bet is then the merge gate alone, judging
Renovate's pull requests with no model key and no sandbox. Before building it, show five maintainers who
use Renovate the shadow report, and build only if three ask to run it.

## Out of scope

- Packaging the merge gate alone (above: a test comes first).
- GitLab or Forgejo support, unless an adopter asks.
- Paid promotion, Hacker News timing, and any contact with a named person on the owner's behalf.
