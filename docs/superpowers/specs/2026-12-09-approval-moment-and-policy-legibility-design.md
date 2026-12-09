# The approval moment and policy legibility: design

**Status:** design, proposed from the competitive research (2026-12-09); not yet put to the owner.
**Scope:** `internal/factory/reconciler` (`implement.go`, `arm.go`, `merge.go`, `gatestatus.go`,
`backtest.go`), `internal/factory/decision` (one row), `internal/factory/config` (one
`merge` block), `api/factory/v1alpha1` (`ApprovalRef`, `BindingStatus`), `internal/factory/forge`
(`SetStatus` target URL), `internal/factory/policyview` (`backtest.go`), `internal/factory/mergepolicy`
(`watch.go`), `internal/factory/evidence` (pace), `internal/factory/fmetrics`, `internal/factory/statuswriter`,
`internal/envelope` (`PRFact.Head`), `internal/summary`, `internal/roomview`, `internal/humanapi`
(approve flow), `internal/chat/slack` (one link button), `internal/app` + `internal/maku` (`maku approve`,
the policy verbs, `maku policy init`), `web/` (approve button, ETA), `charts/agent-factory/files/rules/factory.yaml`,
and the reader pages. **Not here:** the local pre-push check, `/rules` endpoint, `internal/factory/diffcheck`
and the `policy_check` MCP tool, which [local policy check](2026-11-29-local-policy-check-design.md)
already decides (this spec only schedules them and renames around them); warm start and size-aware
ceremony (`2026-12-09-warm-start-and-size-aware-ceremony-design.md`); steering from Slack and MCP,
private approval routing for `forge.push`, and evidence in the PR body
(`2026-12-09-steer-from-anywhere-and-pr-evidence-design.md`); config-as-code, onboarding and the
intake silent states #784/#811 (`2026-12-09-factory-config-as-code-and-triggers-design.md`); review
checks, skills feedback and outcome analytics (`2026-12-09-review-checks-skills-feedback-and-outcomes-design.md`).

File and line references are as of `ee362936`.

## Conclusion first

A maintainer approves the exact head they read, from the room, Slack or the terminal, without typing
a SHA; an approval after a requested revision reaches the gate (#887); and a small push after an
approval keeps that approval only when a deterministic rule, declared in trusted config, says the
push stayed inside what was approved. On the policy side, the backtest replays what the decision saw
(#876), a demoted or diverging policy raises an alert, and the verbs say what they do. Nothing here
lets a model's verdict count toward a merge.

| Moment | Today | After |
|---|---|---|
| Approve without approving an unseen push | wait for the NOW line to clear, or `gh api … -f commit_id=<sha>` with the SHA copied by hand (`merging.md` §Approve the exact head; the room prints the literal `<sha>`, `internal/summary/waiting.go:82`) | **Approve `3f9c1e2`** in the room or Slack, or `maku approve <room>`: a GitHub review by you, `commit_id` the head shown |
| Approval after *Request changes* → revision | dead end: the revised head skips reviewer and gate, no decision, maintainer merges `--admin` (#887) | revised head takes the reviewer → CI → gate path; the approval returns it like any other |
| A one-line push after your approval | `approval_stale`; approve again (`arm.go:294`) | kept when `merge.approvalReuse` allows it (same files, or a CI fix inside declared paths), recorded as `reuse=` and narrated; otherwise stale as today |
| `maku/merge-gate` status | `docs: a human decides, approval_stale` (reason code, no link; `gatestatus.go:29`) | `docs: a human decides: the approval is of an older head`, linking the decision page |
| Backtest with no edit | 22 of 35 "changed" (#876) | 0 changed: front rows come from the record |
| A merged relaxation demotes a live policy | a log line; a restart silently lifts it (`mergepolicy/watch.go:144`, `merge-policies.md:757-759`) | gauge + alert; demotion persisted in `Repository` status, survives a restart |
| Central/repository divergence, shadow disagreement | "Maku ships no alert on these series" (`merge-policies.md:978`) | three shipped alerts |
| Policy verbs | `check` = equivalence with central, `validate` = alias of it, `simulate` = fixture replay (`internal/app/maku_policy.go:24-110`) | `check` = local diff check (11-29 spec), `lint` = is it valid, `fixtures` = fixture replay; `maku policy init` new |
| Promotion progress | counts and blockers on the class card (`web/src/class-card.ts:41-54`, `promote-blockers.ts`) | plus an ETA at the recent pace, and a first-class tally metric |

```mermaid
flowchart TD
  R["revision run ends<br/>(cause human)"] -->|"today: AwaitingHuman, head not noted"| X["dead end (#887)"]
  R -->|"D1"| V["reviewer on the revised head"] --> CI["AwaitingCI"] --> G{"merge gate"}
  A["maintainer: Approve 3f9c1e2<br/>(room · Slack · maku approve)"] -->|"GitHub review, commit_id = shown head"| G
  P["push after the approval"] --> RU{"approvalReuse rule<br/>(trusted config)"}
  RU -->|"files ⊆ approved files,<br/>or CI-fix paths only; caps hold"| G
  RU -->|"otherwise"| S["approval_stale: approve again"]
  G -->|"policy rows, CI, reviewer<br/>re-read on the new head"| M["arm / shadow / human"]
```

## Decisions

| # | Decision | Borrows / rejects |
|---|---|---|
| D1 | **A revision a maintainer asked for goes back through the gate.** `afterWriter`'s human branch (`implement.go:1352`) stops parking the task at `AwaitingHuman`: it notes the new head in `status.pullRequest.headSHA` (today never updated on this path, so `approvalReturn`'s head match at `merge.go:597` can never hold) and continues as the `ci` branch does (`humanCommit` check, `nextVerifier`, `ready`). `scope_changed` still holds the task with a maintainer. `Revised` narration (`narrate.go:551`) says "the reviewer is checking it, then the gate decides" instead of "ready for re-review" | Restores the path #887 expects |
| D2 | **Approve the exact head from where you are**: the room's merge need and the Slack `needs_you` message carry an **Approve `<short head>`** action; the CLI gains `maku approve <room>`. Each posts a GitHub review `event=APPROVE, commit_id=<head shown>` *as the maintainer*: GitHub stays the record of review and the gate's reading of it (`approval`, `arm.go:413`) is unchanged | Approvals' in-PR command (`@claude approvals rerun`) for "act where you read". Rejected: a maku-side approval event the gate would read beside GitHub's reviews (two sources of approval, invisible to rulesets) and a `/factory approve` PR comment (same) |
| D3 | **The web/Slack action is a one-shot GitHub user token, never kept.** It reuses the account link's web flow (`internal/humanapi/githublink.go`: PKCE, state cookie, revoke at once, `:415`) under a separate client, `human.githubApprove`, a GitHub App whose only user permission is `pull_requests: write`. The state binds `{room, repository, pr, head}`; the callback exchanges the code, checks `GET /user`'s id equals the caller's link, posts the review, revokes the token, and redirects to the room. Slack's button is a link to that flow, not an interactive action. The CLI uses the developer's own `gh` (no maku credential) | Link flow's discipline reused. Rejected: widening the link client's permissions (the link must stay read-only proof) |
| D4 | **Deterministic approval reuse, off by default, per repository** (`merge.approvalReuse`, beside `approveToMerge`, `config.go:774`). A maintainer's approval bound to head A carries to a later head B only if every rule in D5 holds; anything unreadable fails closed to today's `approval_stale` | Approvals' `reuse` idea; **rejects its mechanism** (`claude/diff <= same_intent`, an LLM verdict). Prior art for a rule-only form: Gerrit's label `copyCondition` (`changekind:TRIVIAL_REBASE`, `NO_CODE_CHANGE`) and Chromium's Rubber Stamper |
| D5 | **The reuse rules** (all must hold): (1) the approval was *bound* to A by today's rules and recorded (`status.pullRequest.approval`, gains `boundAt`, `reviewID`); (2) A is an ancestor of B (`ChangedFiles` already fails `ErrNotDescendant` on a rebase or force push, `forge/github.go:1680`); (3) B passes the push checks `approvesHead` applies today: reported by the task's runs, pushed before they ended (`arm.go:513-530`); (4) **same files**: every path in A..B is in base..A, **or CI fix**: B's run had trigger `ci` and every path in A..B matches `ciFixPaths`; (5) lines added+deleted in A..B ≤ `maxLines`, reuses of this approval < `maxPushes`; (6) no path in A..B is a gate, steering, upkeep, skill, `protectedFiles` or `requiresApproval` path; (7) the approver's newest review is still `APPROVED` and no maintainer's is `CHANGES_REQUESTED`. Every other row (CI, the reviewer's verdict *of B*, the policy's conditions, breaker, caps) is read again on B | |
| D6 | **A reuse is visible and vetoable**: decision `Rows.Reuse = "<A12>:same_files|ci_fix"` prints `reuse=` in the marker; the room and the PR get "@x's approval of `A` carried to `B`: the push changed only `go.sum`, inside the files approved. Request changes to stop it." posted before the merge pass | Approvals' observe-first transparency |
| D7 | **The gate's status names its reason in words and links the decision**: `statusFor` (`gatestatus.go:29`) uses `reasons.Reasons[r].Short` (`internal/factory/reasons/reasons.go:35`), and `SetStatus` (`forge.go:603`) gains `targetURL`, `<roomsURL>/policies/<owner>/<name>/decisions/<pr>`. Commit status, not check runs: rulesets already require `maku/merge-gate` | Approvals' named check titles ("Results are older than the policy allows"). Rejected: a Checks API check run (new App permission, a second required check name) |
| D8 | **The room shows the real head**: `PRFact` gains `Head` (40 hex, `ValidCommit`) and `Approvable` (no run in progress); `ApproveHow` (`waiting.go:78`) and `card.go:435` print the head, not `<sha>` | |
| D9 | **Backtest replays the decision, not today's pull request (#876).** `Replay` (`policyview/backtest.go:72`) keeps the recorded outcome for every decision that stopped before the policy's own rows (`front`, `arm.go:272`: author, approval, trailer, pause) and for the evidence row (`Rows.Evidence`), since no policy edit reaches them; only `judge` (`arm.go:327`) runs again on the recorded diff, with the recorded `Paused`/`Capped`. `DecideRecorded` (`reconciler/backtest.go:15`) is replaced by `DecideRecordedPolicy(rows, diff, class)`. The two observed defects are both front rows: approvals re-read today read `approval_stale`, and the synthetic `Agent-Run: recorded` trailer mismatches the real one | |
| D10 | **Demotion is a state, not a log line.** The watcher's `demoted` map (`watch.go:275`) is written to `Repository.status.classes[].servedMode=shadow, reason=relaxed` with the relaxed hash (`BindingStatus` gains `demotedHash`), read back at start so a restart no longer lifts it; it lifts on a promotion PR or a file whose hash differs and is a tightening of the relaxed one. A gauge drives an alert | Closes the silent restart |
| D11 | **Ship three alerts** (D-table below) on series that exist plus two new gauges | Approvals' observe mode makes disagreement visible; maku's tally is a script today |
| D12 | **Honest verbs.** `maku policy check` becomes the local diff check exactly as the 11-29 spec Q4 decides (legacy `--config … <file>` dispatch kept); `validate` becomes `lint` and checks validity only (binding errors, `mergepolicy` parse), no equivalence; equivalence stays `maku config migrate check` (exists, `maku_config.go:55`); `simulate` becomes `fixtures`. Old names print the new one on stderr for one minor release, then are removed (upgrading page) | Approvals' small, literal verb set |
| D13 | **`maku policy init`** writes one shadow binding from a catalogue policy (`docs-links`, `docs`, `deps-patch`, `charts/agent-factory/templates/merge-policies-catalog.yaml:12-16`) or a `--files` skeleton, then calls the existing backtest with `kind: bindings` to print "would have held on N of M recent pull requests". It never commits, pushes or applies | Approvals' starter + observe; Warp's "validate before it lands" |
| D14 | **Promotion ETA**: `evidence.Evaluate` (`evidence.go:573`) gains `Pace` (agreed merges in the last 28 days) and `ETAWeeks` = ⌈(minimum − clean) / weekly pace⌉, absent with zero pace. The class card and `maku policy list` say "3 of 5 agreed · about 2 weeks at the last 28 days' pace", or "no agreed merge in 28 days" | Report item 6: show progress, never lower the bar |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | `approvalReuse` lives in the repository's `merge` block (central config or `Repository` CR), not on a `MergePolicy` | It amends `approveToMerge`, which is per repository; a branch never carries it |
| A2 | No grace delay between a reuse's narration and the merge pass | The reuse is narrower than the approval it extends; a veto still stops any later pass (`preMergeRecheck`, `merge.go:1262`) |
| A3 | Reuse is refused on a repository whose ruleset requires approval of the most recent push | GitHub would refuse the merge anyway; `maku repo check` names it |
| A4 | A rebase never reuses in this spec | A patch-identity rule (Gerrit's `TRIVIAL_REBASE`) needs a range-diff the factory does not read; a later slice |
| A5 | The approve flow refuses when the room's head moved since the page rendered (state head ≠ current head), saying "a new commit arrived: read it" | Approving an older commit is legal on GitHub but is never what the button meant |
| A6 | The approve route is behind `noMCPApproval` (`internal/humanapi/mcpdirect.go:110`) and has no MCP tool | An agent with a user's MCP token must not approve |
| A7 | `maku approve` refuses while a run is in progress unless `--head` is given | The CLI form of "wait for the NOW line" |

## Shapes

### Config (`internal/factory/config`, repository `merge`)

```yaml
repositories:
  - name: Smana/runlore-kb
    merge:
      approveToMerge: true
      approvalReuse:                 # absent: no reuse (today)
        sameFiles: true              # A..B only touches files already in base..A
        ciFixPaths: ['^go\.sum$', '_test\.go$', '^web/package-lock\.json$']  # RE2, as allowedFiles
        maxLines: 40                 # added+deleted in A..B; required, 1..400
        maxPushes: 2                 # reuses per approval; required, 1..5
```

Validation: `approvalReuse` without `approveToMerge` is an error; `ciFixPaths` compile as `allowedFiles`
does; a pattern matching a gate path is refused at load (it could never apply, D5.6).

### Status and record

```go
// api/factory/v1alpha1: ApprovalRef gains the binding the gate made.
type ApprovalRef struct {
	By, Commit string
	Stale      string
	ReviewID   int64        `json:"reviewID,omitempty"`
	BoundAt    *metav1.Time `json:"boundAt,omitempty"` // set when approval() first returned "approved" on Commit
	Reused     int          `json:"reused,omitempty"`  // carries so far, ≤ maxPushes
}

// internal/factory/decision: one more token, printed only when set.
Reuse string // "<approved head, 12 hex>:same_files" or ":ci_fix"
```

`approval()` (`arm.go:413`) gains one state between `approved` and `stale`: `reused`, returned only by
`reuseHolds(in, rc, ref)`; `front` treats it as `approved` with `Reason: maintainer_approved` and
`Rows.Reuse` set. New reason code for a refused reuse is not added: it reads `approval_stale` with the
failed rule in `Detail` (`same_files`, `ci_fix_paths`, `max_lines`, `max_pushes`, `guarded_path`,
`not_descendant`, `unreadable`).

### Approve flow (`internal/humanapi`)

| Route | Auth | Does |
|---|---|---|
| `POST /approve/github/start` `{room, head}` | web session, same-origin, `noMCPApproval` | reads the room's facts; refuses unless the task is `AwaitingHuman`/`AwaitingCI` on a PR, `head` = facts head, no run in progress; sets the state cookie; 303 to GitHub authorize |
| `GET /approve/github/callback` | none (state + cookie nonce, as `/link/github/callback`) | exchange (PKCE), `GET /user` id = caller's link, `POST /repos/{o}/{n}/pulls/{pr}/reviews {commit_id, event: APPROVE, body: "Approved from maku room <id>"}`, revoke, 303 to the room |

Config: `human.githubApprove {clientIDFile, clientSecretFile}`, files read at use (strict config rules).
The token lives in the callback's stack only: never logged, stored, put in an error, or on argv.

Slack (`internal/chat/slack`): the `needs_you` merge message gains a URL button "Approve `3f9c1e2` on
GitHub" to `<publicURL>/r/<room>#approve`; the room page starts the flow. No new action id in
`internal/chat/types.go`.

CLI: `maku approve <room> [--head SHA]` reads the room's facts through the broker, then runs
`gh api repos/<o>/<n>/pulls/<pr>/reviews -f commit_id=<head> -f event=APPROVE` with the developer's `gh`.

### Policy verbs (`internal/app/maku_policy.go`)

| Today | After |
|---|---|
| `policy check --config F --repository R <file>` (equivalence) | same argv still dispatches to `config migrate check` (11-29 Q4); bare `policy check` is the local diff check |
| `policy validate …` (alias of the above, `:64`) | `policy lint --config F --repository R <file>`: binding errors only, exit 1 on any |
| `policy simulate …` | `policy fixtures …` (same code, `policySimulate`, `:185`) |
| — | `policy init [--repo R] (--from docs-links\|docs\|deps-patch \| --name N --files RE…) [--json]` |

### Alerts (`charts/agent-factory/files/rules/factory.yaml`)

| Alert | Expr | For | Severity |
|---|---|---|---|
| `MakuFactoryPolicyDemoted` | `max by (repository, class) (maku_factory_policy_demoted) > 0` | 15m | warning |
| `MakuFactoryPolicyDivergence` | `max by (repository) (maku_factory_policy_central_divergence) > 0 or sum by (repository) (increase(maku_factory_policy_dual_decisions_total{agreement="unexplained"}[1d])) > 0` | 1h | warning |
| `MakuFactoryShadowDisagreement` | `sum by (repository, class) (delta(maku_factory_policy_shadow_tally{result=~"changed\|reverted"}[1d])) > 0` | 0m | info |

Each carries `runbook_url` into the merge-policies reference's troubleshooting anchors and replaces
the "ships no alert" sentence (`merge-policies.md:978`).

## Security

- **No LLM verdict counts.** Reuse is a set of path, ancestry and count predicates; the agent reviewer's
  verdict is read on B as today and never substitutes for a maintainer.
- **Trusted inputs only.** `approvalReuse`, `ciFixPaths` and policy bindings come from central config
  or the `Repository` CR (or, cut-over, the default branch's fence file). The reuse rule reads the
  approved diff from GitHub's compare of base..A, never a file on the agent's branch.
- **Fail closed** on every unreadable input: compare truncated (`ErrDiffTooLarge`), not a descendant,
  branch activity unreadable, reviews truncated → `approval_stale`.
- **The approval is the human's.** The review is authored by the maintainer's GitHub account; the
  link id check stops approving as someone else; the user token is single-use and revoked; no secret
  on argv (the CLI path leaves the token inside `gh`).
- **Redaction**: narration names paths (agent-chosen, so rendered through `codeList`'s escaping) and
  commit ids, never diff text. Decision markers stay one-token fields.
- The append-only store is untouched: the room gets a narration event; the decision record is on the PR.

## Observability

| Series (served as `maku_*`) | Labels | Where |
|---|---|---|
| `agent_factory_approval_reuses_total` | `rule` (`same_files`, `ci_fix`), `outcome` (`reused` or the refused rule) | `fmetrics`, from `front` |
| `agent_factory_policy_demoted` (gauge) | `repository`, `class` | `mergepolicy.Watcher` |
| `agent_factory_policy_shadow_tally` (gauge) | `repository`, `class`, `result` (`clean`, `changed`, `reverted`) | `evidence.Refresher` (`internal/app/factory.go:808`), replacing the script as the primary count |
| `agent_factory_policy_promotion_eta_weeks` (gauge, absent with no pace) | `repository`, `class` | same |
| `rooms_approve_flows_total` | `surface` (`web`, `slack`), `outcome` (`posted`, `head_moved`, `login_mismatch`, `github_error`) | broker |

All labels are config-bounded. Effect is read on the existing `maku_factory_human_wait_seconds_total`
and `maku_factory_handoff_to_merge_seconds`. The factory's task span gets `approval.reuse` (rule or
empty); the broker's approve route gets no payload attribute. `scripts/shadow-merge-tally.sh` stays as
the replayable audit of the gauge.

## Tests

- `reconciler` (table-driven, fake forge): #887's timeline as a test: changes requested → revision →
  the revised head gets a reviewer run, reaches the gate, an approval of it returns `reentered_approved`
  or decides; `scope_changed` still holds; `status.pullRequest.headSHA` follows the head.
- `reconciler` reuse: one case per D5 rule failing, plus same-files and ci-fix successes; force push;
  rebase; truncated compare; a guarded path; the third push with `maxPushes: 2`; a veto after the reuse.
- `decision`: `reuse=` prints only when set; the tally script's test keeps parsing the marker.
- `gatestatus`: description uses the short reason, ≤140 runes; target URL set when `roomsURL` is.
- `policyview` (#876 acceptance): replaying every fixture with unchanged bindings → 0 changed; a PR
  whose head moved and gained a later approval replays its recorded outcome; an edit to `maxModifiedLines`
  changes only rows that reached `judge`.
- `mergepolicy`: a relaxation sets the gauge and the status; a restart (new watcher, same status) keeps it.
- `evidence`: pace and ETA from fixed dates (injected clock), zero pace → no ETA.
- `humanapi` (`httptest`, fake GitHub OAuth): state binds head; login mismatch, head moved, revoked
  token on every path, MCP bearer refused, token absent from logs.
- `internal/app`: old verbs print the rename; `lint` passes a non-equivalent valid file; `init`'s output
  parses and its backtest call carries `kind: bindings`.
- `web/` (vitest): approve button disabled while a run is in progress; ETA text; `charts` render test
  holds the three alerts.

## Rollout (each a mergeable PR)

1. **#887**: D1, its test, status.md row 423 moved out of "limit". S.
2. **#876**: D9. S.
3. **Legible gate**: D7, D8 (status words + link, real head in the room). S.
4. **Approve from anywhere**: `maku approve`, then the web flow and Slack button behind `human.githubApprove`. M.
5. **Approval reuse**: config, `ApprovalRef` fields, D5/D6, metric, docs. M.
6. **Silent policy states**: D10, D11, the gauges. S.
7. **Verbs**: D12 renames and `lint`; then the 11-29 spec's slices (diffcheck, `/rules`, local `policy check`, `policy_check` MCP) land on the freed name. M (mostly the 11-29 spec's).
8. **`policy init` and ETA**: D13, D14. S.

Reader pages: `use/workflow/merging.md` (approve the exact head becomes one button), `use/automation/merge-policies.md`
and `reference/merge-policies.md` (reuse, alerts, verbs, demotion), `reference/metrics.md`,
`use/interfaces/cli.md`, `use/cheat-sheet.md`, `operate/upgrading.md` (renamed verbs, `githubApprove`), `status.md`.

## What the 11-29 spec already decides (not redone here)

Shared evaluator `internal/factory/diffcheck` with parity tests against the gate; read-only
`GET /api/policy/repositories/{o}/{n}/rules`; diff collection modes and caps; exit codes 0/1/2;
`gitleaks` on added lines with no secret echo; `policy_check` as the eighth default `maku mcp` tool with
root containment; no GitHub Action, no new policy language, no LLM pass. None of it exists at
`ee362936` (`internal/factory/diffcheck` absent). This spec adds only the verb renames around it and
the pre-push hook line in `maku policy init`'s output (`maku policy check --committed`).

## Open points

- Whether reuse should also apply with `approveToMerge` off (an approval then hands off to a human
  merge, so reuse would only change what the room shows).
- Whether `human.githubApprove` can be the factory App's user side rather than a third App
  (fewer Apps; but the factory App's installation permissions are wider than one review).
- Whether `MakuFactoryShadowDisagreement` should page at all, or only feed the policy page.
