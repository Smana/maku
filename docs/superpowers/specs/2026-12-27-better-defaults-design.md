# Better defaults for every task: design

**Status:** design, from the grilling of 26 and 27 December 2026. **Order:** after
[rules live in the repository](2026-12-27-rules-live-in-the-repository-design.md), before
[recommendations](2026-12-27-recommendations-design.md). It changes how existing runs behave and adds no capability, so it fits the pause on new
areas until 31 March.

Facts are as of `d764b906`, 2026-12-27.

## Conclusion first

Three of the things developers complain about most start in Maku's own defaults. This design changes the defaults, so no one has to read advice about
them.

| Frustration | What Maku does today | After |
|---|---|---|
| It changed more than I asked (51%) | No brief asks for a small change, and reviewers are told that unasked work is not a finding | The brief asks for the smallest change. The reviewer lists what was not asked for. Nothing is blocked |
| It said done, and it was not (41%) | A repository's own checks run only if a maintainer turned them on, though three pages say `standard` runs them | Declared checks run in every workflow |
| I don't know where to look (68%) | The hand-off says why it waits, not where to look | The hand-off comment and the room card list the same facts from the diff, and the reviewer adds one line |

```mermaid
flowchart LR
  brief["Brief:<br/>smallest change"] --> impl["Implementer"]
  impl --> checks["Repository checks,<br/>when declared"]
  checks --> pr["Pull request"]
  pr --> rev["Reviewer:<br/>Look first, Not asked for"]
  pr --> facts["Maku: outside the scope,<br/>no test changed, largest file"]
  rev --> you["You decide"]
  facts --> you
```

## Decisions

### B1. The brief asks for the smallest change

Every implementer brief, first run and revisions, gains:

> Make the smallest change that passes the acceptance checks. No other refactor, rename, reformat or fix: list it under "What was left out".

A revision says "that answers the messages below" in place of "that passes the acceptance checks". Skill requests keep their own text: a skill is a new
file, not a change to keep small.

The sentence is short (139 bytes) because a brief shares AgentRun's 16,384-byte `task.text` limit with `ResumeNotice`, which `resumeBrief()` prepends straight onto the lost run's `x.TaskText` without rebuilding the brief. Trimming 24 bytes from `prBodyInstruction` (`278` → `254` bytes) keeps a 14,336-byte issue inline on a standard first run (`15,977` bytes fresh, `16,375` bytes with the 398-byte disruption notice — 9 bytes under the limit). Only when a longer repository name (up to 140 chars) or login (up to 39 chars) eats past those 9 bytes does `fit()` replace the issue text with a pointer to the room's copy, so a resumed run still fits within 16,384 bytes.

The pull request already has a "What was left out" section. It becomes the place for what the agent noticed and did not do.

### B2. The reviewer names it, and blocks nothing

Two lines join the reviewer's summary, on an approval as on a request for changes:

```text
Look first: internal/store/seal.go, the lock is now taken before the read.
Not asked for: renames the helper in internal/store/rows.go.
```

| Line | Rule |
|---|---|
| `Look first:` | Always. One line: the file or function where a mistake would cost the most, and why |
| `Not asked for:` | Only when there is something. It is never a reason to answer `changes` |

A file inside a "leave alone" path stays a defect, as today. So does a file outside the task's `Touches` paths.

The lines are text in the summary, not new fields. The verdict comment on the pull request already carries that summary for a public repository, and the
room for an internal one. An approval with no comment stops being a complete answer in the brief. If a reviewer still sends one, it counts as
today.

### B3. Maku adds what it can compute

The hand-off comment, the one that asks a person to review, gains a short block:

```markdown
**Where to look first**

- Outside the issue's scope: `internal/chat/slack/home.go`, `go.mod`
- Code changed and no test did
- Largest change: `internal/store/seal.go` (+212 −40)
```

| Fact | When it is said |
|---|---|
| Outside the scope | The issue has `Touches` entries, **all** of them paths (including known extensionless root files such as `Makefile`, `Dockerfile`, `Taskfile`, `CODEOWNERS`, `LICENSE`, `README`), and a changed file matches none. Prose such as "the login page" makes this fact unknowable, so it is left out |
| In a "leave alone" path | A changed file matches one of those entries that is a path (same path rule, extensionless root files included) |
| No test changed | At least one code file changed and no test file did. Tests are the repository's declared `tests.paths` when it has them, else common names such as `_test.go`, `.spec.ts`, `test_*.py` and `tests/` |
| Largest change | At least two non-empty, human-written files remain after skipping lock files, vendored, generated, and 0-line files (so `a.go` + `go.sum` emits no `Largest change` line) |

- At most five files per line, then "and 3 more"; at most four lines, each bounded to 512 bytes.
- No fact, no block. A diff that cannot be read adds nothing and delays nothing.
- It is on pull requests the factory wrote. An adopted dependency update has no issue scope to compare with.
- It appears on GitHub (in the hand-off comment, where people read the diff) **and** compactly in the room UI on the `merge` / `review` card (`web/src/needs.ts`). The factory carries the same computed lines on `envelope.PRFact.LookFirst`, projected through `summary/v1` as `status.pr.lookFirst` (no new route, no migration, no block when empty; never repeats the full PR comment).
- **Upgrade order:** `maku-broker` must upgrade before `maku-factory`, because `internal/bridgeapi/system.go` decodes `TaskFacts` with `DisallowUnknownFields()`.
- It never changes a decision of the merge gate.

### B4. Declared checks always run

`.github/agent-checks.yaml` on the default branch is the switch. When it is there and valid, an implementer or tester run of **any** workflow runs the steps
that match the changed files before it says it is done.

| `checks` on the workflow's implementer stage | Repository declares checks | Today | After |
|---|---|---|---|
| Not set | Yes | Off | **On** |
| Not set | No | Off | Off |
| `true` | Yes | On | On |
| `true` | No | On, and does nothing but open the install network | Off |
| `false` | Either | Off | Off |

- **`checks: false` becomes the way out**, for an install or a workflow that does not want the time.
- **Installed workflows get it too.** The installer writes the three workflows into each install's values, without `checks`. "Not set" is what changes
  meaning, so nobody has to edit them.
- **Public repositories only**, as today. An internal repository's checks stay off: its runs have no install network.
- **Nothing opens for nothing, and deletions turn checks off.** `repofiles.Tracker.RecordAbsent` must clear `lastValid` for `FileChecks` as well as `FileFence`, so deleting `.github/agent-checks.yaml` stops `runsChecks()` immediately and across restarts (today it clears only `FileFence`). The install network window, the "Evidence" comment, and the first run's start comment (`sandboxNote`) all follow the same `s.Checks` / `runsChecks` decision — `sandboxNote` never decides from a live `FileAt` read whether checks are declared, so the start comment and the run never disagree. A repository without the file sees no difference except in one sentence: its start comment says that it declares no checks, and how to.
- **Declarative status visibility.** `Repository.status.config.checks` reports `declared`, `absent`, or `invalid` (computed from `repofiles.Tracker` alongside `lastValid[]` and `ConditionConfigValid`), shown as a `Checks` column in `kubectl get repository` and on the repository page (`/policies/<owner>/<repo>`), noting when `ConfigValid` is false and a previous valid revision in `lastValid[]` still serves.
- **A task already running** keeps what was decided when it started.

The cost is the time the checks take: 352 seconds in the one run measured, for a repository with a full gate. Steps are chosen by path, so a
documentation change usually runs few.

### B5. The docs say what happens

Three pages promise checks in `standard`; they become true. Two others call checks an option of a workflow; they change. The upgrade note says that runs of
a repository with declared checks take longer, and how to turn them off.

## What does not change

- What a policy may merge, and what blocks a merge.
- The number of review rounds, and what sends a pull request back.
- Reviewer and scoper runs: they run no repository checks.

## How we know it works

1. A first brief and a revision both carry the sentence; a skill request does not. A 14,336-byte issue on the standard test repo/login keeps its inline text (`15,977` bytes fresh, `16,375` bytes resumed); a longer repo/login combination that would exceed 16,384 bytes on resume falls back to the room pointer.
2. A reviewer brief asks for both lines, and says that unasked work is no reason for `changes`.
3. Each fact of B3 appears for a diff that has it and is absent when its condition is not met — including prose scope, extensionless root files (`Makefile`), and `a.go` + `go.sum` (no `Largest change` line) — and the same `LookFirst` lines render on the room UI's `merge`/`review` card when non-empty.
4. The table of B4, row by row, for `quick`, `standard` and `careful`.
5. A repository with no declaration (including one that deleted `.github/agent-checks.yaml`) clears `LastValid`, opens no install network, gets no Evidence comment, and its `sandboxNote` matches `s.Checks`. `kubectl get repository` and `/policies/<owner>/<repo>` report `declared` / `absent` / `invalid`.
6. Four weeks before and after the release, on public tasks: the median number of changed files, the share of tasks a person steers or sends back, and
   the median run time. These three numbers decide whether B1 and B4 stay as they are.

The third number may get worse: that is the price of B4. If it grows by more than the checks' own time, look for the cause first.

## Decisions from the grilling

| # | Question | Answer |
|---|---|---|
| Q20 | Fix Maku's defaults or recommend around them | Fix them first, in their own spec |
| Q21 | An agent does more than asked | Tell it not to, and list the extras |
| Q22 | Who says where to look | Facts from Maku, one line from the reviewer |
| Q28 | When repository checks run | Whenever the repository declares them |

Chosen while writing, not asked: the two lines as text rather than fields (B2), silence when a scope is prose (B3), showing the same compact `LookFirst` facts on both GitHub and the room UI's `merge`/`review` card (B3, updated in review), broker-before-factory upgrade order (B3), `RecordAbsent` clearing `FileChecks` and `Repository.status.config.checks` visibility (B4), and `checks: true` no longer opening the network for a repository that declares nothing (B4).

## Sources

- Developers and coding agents, 203 answers: [arXiv 2611.10058](https://arxiv.org/abs/2611.10058)
- Code review, 377 engineers and engineering leaders:
  [LeadDev, 2026](https://leaddev.com/wp-content/uploads/2026/11/FINALL-AI-Code-Review-Report-2026.pdf)
