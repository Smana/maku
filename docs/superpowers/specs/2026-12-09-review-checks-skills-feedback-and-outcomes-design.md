# Review checks, skills feedback and outcome analytics: design

**Status:** design, proposed from the competitive research (2026-12-09); not yet put to the owner.
Every decision below is the author's recommendation and is open in review. Items #11, #12 and #13
of the research report ("What to build, in order"). **Scope:** a new `internal/factory/reviewcheck`
(the check files: read, validate, select, fingerprint); `internal/factory/reconciler` (`team.go`,
`text.go`, `arm.go`, `select.go`, `merge.go`, `outcome.go`, `watch.go`); `internal/factory/reasons`;
`internal/factory/stages` (the report's outcome columns); `internal/factory/fmetrics`;
`internal/factory/config` (one `reviewChecks` block, one probe kind); `internal/factory/upkeep`
(the `knowledge` probe); `internal/envelope` (two message kinds, one loop end); `internal/mcp`
(two harness-only tools); `internal/bridgeapi` and `internal/store` (the check pin, one migration);
`internal/verdictpost` (findings comment); `internal/summary` (a `skills` fold); `internal/humanapi`
(the knowledge inbox); `internal/maku` (`maku outcomes`, `maku learning inbox`); `web/`;
`images/maku-harness` (`agent_run.py`, `loop_policy.py`); the agent-factory dashboard; the reader
pages. **Builds on, does not redo:** [skills for task runs](2026-12-04-skills-for-task-runs-design.md)
(pins, D30 footer, D39–D44 recommendations, D41 outcome line),
[repository lessons, taught first](2026-12-01-learning-teach-first-design.md) (lesson states, codify,
slice 3 proposals) and, through it, the withdrawn
[developer-journey learning](2026-11-29-developer-journey-learning-design.md), whose evaluation gate
stays withdrawn. **Not here:** the shadow tally as a first-class metric and policy ETA
(`2026-12-09-approval-moment-and-policy-legibility-design.md`, its D11 and
`agent_factory_policy_shadow_tally`); the per-head PR Evidence comment
(`2026-12-09-steer-from-anywhere-and-pr-evidence-design.md`, its D9); warm start and size-aware
ceremony (`2026-12-09-warm-start-and-size-aware-ceremony-design.md`); config-as-code schemas, new
routine triggers and onboarding (`2026-12-09-factory-config-as-code-and-triggers-design.md`).

File and line references are as of `ee362936`.

## Conclusion first

Three loops that maku half-closes today get closed with data it already records.

1. **Review checks.** A repository keeps review criteria as Markdown files under `.agents/checks/`,
   scoped by the directory they sit in. Every reviewer run gets, after its verdict, one fresh
   tool-less pass per check whose scope the diff touches. The factory reads the files from the
   default branch, never from the agent's branch. Findings appear in the room and on the pull
   request as advice. They never enter the merge gate. A maintainer dismisses a finding with a reason,
   and that finding is not raised again on that pull request. A finding counts as accepted only when
   a later commit changes the line it cites.
2. **Skills feedback.** Every surface that reads `summary/v1` shows which skills each run loaded.
   Trial findings 2 and 5 are fixed. Run skills get their reference-cluster proof. One knowledge inbox
   per repository joins what lessons, skills and checks already flag. A weekly `knowledge-upkeep`
   routine drafts the inbox's consolidations as one pull request held for a human.
3. **Outcomes.** `maku outcomes` and two dashboard panels show cost per merged PR, merge rate per
   class, shadow agreement and review-finding acceptance from series and folds that mostly exist.
   One `evaluation.treatmentModel` trial is switched on under a verdict rule frozen before it starts.

| | Today (`ee362936`) | After |
|---|---|---|
| Repository review criteria | a reviewer-role skill the model may or may not load (D9, "never invoked in 56%"); prose in the steering note | `.agents/checks/*.md`, one pass each, run whenever the diff is in scope |
| Review findings | free text in `review_verdict` (`payloads.go:78`); no ids, no memory | `review_findings` with ids, a fingerprint, `/factory dismiss`, and fixed, dismissed or ignored per finding |
| Loaded skills outside the web Skills fold | `GET /api/rooms/{id}/skills` only (`humanapi/skills.go:543`) | a `skills` fold in `summary/v1`: room page, `maku status --json`, the `task` and `room` MCP tools |
| Trial finding 5, an already-done task | the judge's `not_yet` → `stalled` (`loop_policy.py:397`) → step-up (`stepup.go:22`) | `no_change` → `NoOp` |
| Knowledge to maintain | four places: suspended lessons, codify-ready lessons, Recommended cards, unused skills | one inbox, and a weekly routine that drafts |
| Cost per merged PR, merge rate per class | Grafana only (`agent-factory.json` "Cost per merged pull request, by workflow"); `maku stages` has per-model USD/merged only | `maku outcomes` per class; panels by class |
| Model trial | mechanism shipped (`evaluation.go:37`), "No trial is configured" (`status.md:212`) | one trial, a frozen rule, a verdict in the ledger |

## What exists, verified

| Claim in the report | Finding on `ee362936` |
|---|---|
| "per-run loaded-skill list in the API" is missing | **Partly shipped.** The human API serves each run's offered, loaded and refused skills (`humanapi/skills.go:593-603`, route `server.go:418`). The gap is that `summary/v1` (`summary.go:234`) and so the CLI and MCP surfaces do not carry it |
| Cost per merged PR is missing | **Shipped as series and panels.** `agent_factory_task_usd_total` and `agent_factory_task_outcomes_total` (`fmetrics.go:593-597`, merged is `accepted\|merged_human`), panels by workflow, role, cohort and harness. `stages.ModelReport.USDPerMerged` (`report.go:50`). Missing: per-class USD/merged and merge rate as a product surface |
| Shadow agreement | Specified by the approval spec (D11, the tally gauge). This spec only reads it |
| Knowledge-suggestion inbox | **Parts shipped.** Recommended cards fed by lessons (D39, `internal/skillrec/rules.go`), "ready to codify" (teach-first §Lifecycle), suspended-first listing. Lesson **proposals (slice 3) are designed but not started** (`status.md:345-346`). The inbox lists them once they exist and does not build them |
| Trial findings 2 and 5 open | **Confirmed open.** No change touches either: `reviewerRules` (`text.go:1394-1402`) says nothing about skills, and `decide()` ends two no-commit continuations `stalled` (`loop_policy.py:397-398`) |
| Run skills not proven live | **Confirmed.** `status.md:271` is `state="active"`. Trials 1–4 ran on the local demo only |

## Review checks

```mermaid
sequenceDiagram
  autonumber
  participant G as GitHub (default branch)
  participant F as maku-factory
  participant B as maku-broker
  participant H as Reviewer harness (agent-run)
  participant P as Pull request
  F->>G: at reviewer start: tree, .agents/checks/**.md at the default head
  F->>F: validate, select by the PR diff, fingerprints dismissed on this PR
  F->>B: POST /v1/review-checks/pin (run, commit, checks, dismissed)
  B->>B: store the pin, post review_checks_pinned (names, blob SHAs)
  H->>H: reviewer conversation ends with room_verdict
  loop one fresh pass per selected check, no tools
    H->>B: room_review_checks (the pinned text)
    H->>H: model call: check text + the in-scope diff, fenced as data
    H->>H: validate findings against the diff's hunks
  end
  H->>B: room_review_findings (per check: findings or clean)
  B->>P: one comment per head (public rooms), quoted inert
  F->>F: later heads, /factory dismiss, PR end: fixed, dismissed or ignored
```

### The file

```markdown
---
name: sql-in-store-only
description: SQL is built only in internal/store, with $n parameters.
severity: high
paths: ['\.go$']
---
Flag any SQL string built outside internal/store, and any query that formats a value into
its text instead of passing it as $1, $2. Cite the line that builds the string.
```

| Rule | Value |
|---|---|
| Location | `.agents/checks/<name>.md` at the root covers every path. `<dir>/.agents/checks/<name>.md` covers paths under `<dir>/`, as Amp scopes it |
| Front matter | closed keys: `name` (`[a-z0-9-]{1,40}`, the file's base name), `description` (≤ 200 bytes), `severity` (`high`, `medium`, `low`: ordering and display only), `paths` (optional, RE2 patterns searched against each changed path, as `agent-checks` `paths` reads them in sandbox-checks D5) |
| Body | ≤ 4 KiB (a routine prompt's bound), UTF-8, with no control or format character other than newline and tab. This is `steering.Validate`'s character rule (`steering.go:53-57`), shared through an exported helper |
| Per repository | at most 32 files read. Past that, the first 32 by path are read and the rest are flagged "not read: over the limit", as skills D9 does |
| Per review | at most 8 selected, ordered by severity, then the deepest directory, then name. The rest are recorded "not run: over the limit" |
| Invalid file | not run. The room and `/learning` name the rule it broke |

### Decisions

| # | Decision | Borrowed from, or rejected |
|---|---|---|
| D1 | **Checks are files in `.agents/checks/`, not a skill kind.** A reviewer-role skill depends on the model choosing to load it (skills D9, D3). A check runs every time its scope is touched | Amp checks ("more reliable than stuffing criteria into AGENTS.md"). Rejected: `metadata.maku-check: "true"` on a skill, which keeps the load-or-not problem |
| D2 | **The default branch only, pinned by commit at reviewer start.** The factory reads the tree (`forge.Tree`, `github.go:1993`) and blobs at the default head, as `skillpin.Reader.skillDirs` does (`skillpin.go:113`). It posts the pin to the broker, which stores the text and puts only names and blob SHAs into the room, as skills D8 does. A pull request is always reviewed against the checks it did not write | The report's "do not copy": Warp's "branch runs load the branch's own skills". Approvals reads policy from the default branch only |
| D3 | **An agent pull request that touches `.agents/checks/` is held**, reason `review_check_path`, beside `steering_path` (`arm.go:260-262`, `select.go:124-126`, `merge.go:557`, `reasons.go:220`, `policyview/timeline.go:74`, `summary/waiting.go:182`) | Steering-note fencing (scoper SC3). A model never edits its own review criteria |
| D4 | **One fresh, tool-less model call per check, in the reviewer's pod, after `room_verdict`.** The input is the check's text, then the PR diff limited to the check's scope and `paths` (≤ 64 KiB, cut at hunk boundaries), then the changed paths. The diff sits between nonce fences as data, as the judge's input does (`loop_policy.judge_input`, `loop_policy.py:195`). The model alias is `reviewChecks.model` (default `tier-light`), and the call runs under the reviewer run's meter and ceiling | Amp's one subagent per check, made cheaper. The completion judge is the in-repo precedent (fresh context, no tools). Rejected: tool-using passes, which cost a conversation per check and let diff text drive tools. Rejected: passes inside the reviewer's own conversation, which would let them shape its verdict |
| D5 | **The verdict is recorded first and never changed by a pass.** Passes start only after the reviewer's `room_verdict`. A reviewer run that ends by deadline or error records the checks `skipped` with that cause | The report's first "do not copy": no LLM verdict counts toward a merge. Approvals' "Advisory classifiers (not counted toward this verdict)" |
| D6 | **Findings are validated mechanically.** A reply is strict JSON: `{"findings":[{"path","quote","title","detail"}]}`, at most 5 per check, `title` ≤ 120 bytes, `detail` ≤ 600. A finding anchors by quoting the code it cites, and the validator matches the quote to a line, whitespace-insensitive, new side of the hunk first: the model never supplies a line number. A finding whose `path` is not in the in-scope diff, or whose quote matches no line inside an added or changed hunk, is dropped and counted `off_diff`. An unparseable reply records the check `invalid` with no findings | The judge's rule that "a verdict that cites none is discarded" (`loop_policy.py:253`); Alibaba's Open Code Review anchors findings by quote |
| D7 | **A fingerprint is deterministic:** SHA-256 over the check name, the path and the trimmed text of the cited line at the reviewed head, cut to 16 hex. Ids are `F-<n>`, a sequence per task. The same fingerprint on a later head is the same finding, "still open", not a new one | Cursor's "dismissed with reason is never re-raised". Rejected: matching on the model's wording, which varies run to run |
| D8 | **Dismissal is `/factory dismiss F-<n> <reason>`** on the pull request conversation. The reason is 10–280 bytes, redacted, and required. The command takes the `/factory skill-override` shape: its own first line, unedited, outside a fence (`skillscan/comment.go:28,70`; `commandLine`, `watch.go:529`). Who may: a maintainer with `/factory` standing, or on a review-only task (`startReviewOnly`, `team.go:156`) the PR's author too. The factory records `review_finding_resolved` in the room and answers in the thread. The next pin carries the PR's dismissed fingerprints, and the harness drops a matching finding before posting, counted `suppressed` | Cursor Bugbot and Security Review. The record is the PR's own comment, so the audit is where the reader is |
| D9 | **Accepted means fixed in code.** For each open finding, at every new head and at PR end, the factory compares the cited line: changed or deleted by a commit after the finding's head means `fixed`. A dismissal means `dismissed`. A PR that merges with the finding still open means `ignored`, and one closed unmerged means `closed`, which is excluded from the rate. Acceptance is fixed ÷ (fixed + dismissed + ignored) on merged PRs | Devin: "resolved counts include only findings fixed in code", with fixed/rejected/ignored splits. A line can change for an unrelated reason. That error is accepted and documented, because a model judging "was it fixed?" would be the LLM verdict rejected above |
| D10 | **Findings advise, in three places only:** (a) the room, as a card under the verdict; (b) one PR comment per reviewed head, posted by the broker's verdict poster under its marker scheme (`verdictpost/poster.go:85`), on public rooms only and quoted inert like a verdict (`poster.go:93`); (c) a revision brief, when a revision runs anyway for another reason, as a fenced `REVIEW-FINDINGS-<nonce>` block: "advisory: fix, or say in the PR why not". A finding never starts a revision, never holds the gate, and never reaches `arm.go` | Rejected: Bugbot Autofix as the default, which would turn a model's opinion into spend on every PR. `reviewChecks.autofix` stays an open question (Q2) |
| D11 | **Review-only tasks run checks too.** `startReviewOnly` gets the same pin, on PRs the factory did not write | Bugbot's place on every PR. It is the cheapest Bugbot equivalent maku can offer |
| D12 | **Name.** The path stays `.agents/checks/` for interchange with Amp. In code and prose the concept is "review checks" (`review_check_*`, `review_findings`), because "checks" already names `.github/agent-checks.yaml`, `checks_result` and `MessagePayload.Checks` | |

### Shapes

```yaml
# Factory config (internal/factory/config): off by default; a repository with no
# .agents/checks/ has the feature off with no switch, as skills D3 does.
reviewChecks:
  enabled: true
  model: tier-light        # a gateway alias (config.IsAlias)
  maxPerReview: 8          # 1..8
```

```go
// internal/envelope: two message kinds, structured payloads beside ChecksResult.
const (
	KindReviewChecksPinned MessageKind = "review_checks_pinned" // names, dirs, blob SHAs; never text
	KindReviewFindings     MessageKind = "review_findings"
)

type ReviewFindings struct {
	Head   string              `json:"head"` // 40 hex, the head the passes read
	Checks []ReviewCheckResult `json:"checks"` // ≤ 8
}

type ReviewCheckResult struct {
	Name     string          `json:"name"`
	Blob     string          `json:"blob"`
	Result   string          `json:"result"` // findings | clean | invalid | skipped
	Reason   string          `json:"reason,omitempty"` // ≤ 200: deadline, budget, over_limit, ...
	Findings []ReviewFinding `json:"findings,omitempty"` // ≤ 5
	Dropped  int             `json:"dropped,omitempty"`  // off_diff + suppressed
}

type ReviewFinding struct {
	ID          string `json:"id"`          // F-<n>, assigned by the broker on append
	Fingerprint string `json:"fingerprint"` // 16 hex (D7)
	Path        string `json:"path"`
	Line        int    `json:"line"`
	Severity    string `json:"severity"`    // the check's, never the model's
	Title       string `json:"title"`
	Detail      string `json:"detail"`
}
```

| Piece | Where |
|---|---|
| Pin route | `POST /v1/review-checks/pin` on `:8443`, admitting `system:factory` alone, beside `/v1/skills/pin` (`bridgeapi/server.go:220`) |
| Storage | migration `review_check_pins` (run, repository, commit, entries, dismissed fingerprints): `rooms_broker` `SELECT, INSERT`, with no `UPDATE` or `DELETE`. `rooms_retention` deletes with the room. `events` grants and RLS are untouched |
| Harness tools | `room_review_checks` (read the pin) and `room_review_findings` (append), `Roles: reviewer`, `HarnessOnly: true`, beside `room_checks` (`mcp/tools.go:162`) |
| Harness | `review_passes()` in `agent_run.py`, called in `main()` after the reviewer's conversation, using `ask_judge`'s gateway call (`agent_run.py:2059`). An older broker that lacks the tools means no passes, a log line and an unchanged run |
| Room and CLI | `summary/v1` gains `reviewFindings` (open, fixed, dismissed counts and the open list), rendered through `internal/roomview`'s inert path. The web room shows a card under the verdict |

### Security

| Rule | How |
|---|---|
| Config from the trusted base only | D2, D3. The pin is per run and survives a resume, as skills D23 does |
| No LLM verdict toward a merge | D5, D10. A table test in `reconciler` asserts that `arm` decisions are identical with and without `review_findings` events in the room |
| Nothing unredacted leaves | `redact` runs on the `review_findings` payload on append. Titles and details are agent text, so the PR comment quotes them in a code block and they notify nobody |
| Diff text steering a pass | Fenced as data. The worst case is a missed or invented advisory, capped at 5 per check and dropped when off-diff |
| Internal rooms | No PR comment (`poster.go:93`'s C7 rule). The room and the metric still record findings |
| Cost | Under the reviewer's ceiling. Before each pass the harness checks the remaining run budget, and it records `skipped: budget` rather than overrun |

## Skills feedback

| # | Decision | Borrowed from |
|---|---|---|
| D13 | **`summary/v1` gains `skills`:** one entry per run, `{run, role, commit, loaded: [name], offered: n, stoppedAfterLoad: [name]}`, folded from `skills_pinned` and `skill_loaded` (`envelope/skill.go:14-15`). `loaded` counts `served` loads only, the set the D30 footer prints (`pr_footer.py:30-32`). The room page, `maku status --json` and the `task` and `room` MCP tools carry it with no new route | Devin v3 Sessions API "returns the skills each session used" |
| D14 | **Trial finding 5: an empty diff ends `no_change`, not `stalled`.** In `loop_policy.decide` (`loop_policy.py:376`), if the head has no commit past the merge-base with the default branch, the tree is clean, and one continuation has already been sent, the run ends `no_change`. The run succeeds with no PR, and the reconciler's existing path ends the task `NoOp` (`implement.go:1133`) with reason `no_change` ("the default branch already satisfies the task; the agent's last message says why"). No step-up follows, unlike `stalled` (`stepup.go:22`). A committed or pushed run never qualifies (#476) | Trial 1, finding 5. Today the loop pays two continuations, a step-up and a second run (trial 3's `solo` → `pair`) |
| D15 | **Trial finding 2: the reviewer is told whose skills it sees.** `reviewerRules` (`text.go:1394`) gains one sentence: skills and scripts named in the pull request are the implementer's, and the reviewer runs only skills offered to it. The brief lists the implementer's loaded skills as `name@commit, not offered to you` (data, from D13's fold) | Trial 1, finding 2 |
| D16 | **Prove run skills live.** On a reference cluster, one repository runs with one implementer skill with a script and one reviewer skill, across ≥ 10 labelled tasks within 14 days. The evidence: pins and loads in rooms, `Agent-Skills` footers, one stop and resume, one SkillSpector scan, one `no_change` task (D14), and the D41 outcome line past "not enough runs yet" (≥ 5 ended). The results go to an ai-native-ref runbook, as the lessons proof did (`status.md:155`). After that, `status.md:271` moves to live | Teach-first's definition of done |
| D17 | **One knowledge inbox per repository**, `GET /api/knowledge/inbox?repository=` on the human API, with no new store. It joins rows that already exist, plus three new deterministic kinds, each with evidence links and the existing action | Devin's "pending knowledge suggestions" |
| D18 | **A weekly `knowledge-upkeep` routine drafts and never decides.** It is a catalog `Routine`, inert until bound, `mode: pr`, `cron: "0 6 * * 1"`, with a new zero-token probe `knowledge` that reads D17's inbox over the system API. It starts one task when at least one draftable item exists. The task's brief lists those items between nonce fences. Its PR may touch only steering notes, `.agents/skills/` and `.agents/checks/`, so `steering_path`, `skill_path` or `review_check_path` always holds it for a human. It carries `Agent-Codifies: L-12, L-15` for lessons it folded into a note. The factory, not the run, checks that every id was in the brief's closed set, then marks those lessons `codifying` with the PR. The existing `codify.Watcher` finishes them on merge (`codify/watch.go`). The run never accepts, dismisses, stops or edits a lesson (teach-first trust rules) | Devin's weekly scheduled knowledge maintenance ("review pending suggestions, dedupe, resolve conflicts"), as an upkeep routine. Rejected: an agent that resolves the inbox itself |

Inbox kinds (D17):

| Kind | Source | Action offered | Draftable by D18 |
|---|---|---|---|
| `lesson_proposed` | teach-first slice 3, once it ships | Accept, Dismiss | no |
| `lesson_suspended` | 3 "not relevant" votes (shipped) | Resume, Stop | no |
| `lesson_codify_ready` | ≥ 10 recalls over ≥ 3 weeks, no vote (shipped) | Codify | yes |
| `lesson_over_cap` | lessons omitted by the recall cap in the last run (shipped) | Stop, Codify | yes |
| `skill_recommended` | Recommended cards, D39 and D44 (shipped) | Draft it, Copy prompt, Dismiss | no: Draft it already exists |
| `lesson_duplicate` (new) | an active lesson whose normalised text occurs in its class's steering note on the default branch | Stop | yes: the note already says it |
| `lesson_overlap` (new) | ≥ 2 active lessons of one class whose path globs intersect | Edit | yes: merged into one note line |
| `check_noisy` (new) | a check with ≥ 10 resolved findings over 30 days and dismissed ≥ 50% | Edit the check (GitHub link) | yes |

Dismissing an inbox row reuses the Recommended dismissal (D42: remembered until new evidence). The
inbox heads `/learning` as an "Inbox" tab, with counts in the tab title. `maku learning inbox
[--json]` prints the same list. No notifications, as D42.

## Outcome analytics

| # | Decision | Borrowed from |
|---|---|---|
| D19 | **No new spend series.** Cost per merged PR and merge rate per class read the existing counters (`fmetrics.go:593-597`, merged = `accepted\|merged_human`, `report.go:352`). The dashboard gains two panels: "Merge rate by class (30 d)" and "Cost per merged PR by class (30 d)" | Copilot org metrics (merges, time to merge); Warp's spend and PR-productivity dashboard |
| D20 | **`maku outcomes [--repo R] [--class C] [--last N] [--json]`** reads `GET /v1/stages` (`api/stages.go:20`) through the broker's `/api/stages` (`maku/client.go:771`). `stages.ClassReport` gains `Outcomes map[string]int` (the eight task outcomes), `USDPerMerged`, and `Findings {raised, fixed, dismissed, ignored}`, the last folded from Task status. The fold and its 500-task window are unchanged. `maku stages` stays the per-stage view and `maku outcomes` the per-class one | Devin analytics tabs. Kept on the existing fold, so there is one number per question |
| D21 | **Shadow agreement is read, not built.** `maku outcomes` prints the approval spec's `agent_factory_policy_shadow_tally` per class (clean, changed, reverted), served from `evidence.Refresher` through the same route | The approval spec, D11 |
| D22 | **Review-finding acceptance is a counter**, counted once per finding at PR end in `outcome.go` (beside `TaskOutcome`, `outcome.go:262`), with a per-check fold in `maku outcomes --json` only | Devin's fixed/rejected/ignored; Bugbot's "resolved by merge time" rate |
| D23 | **Switch on one trial, with a frozen rule.** The reference cluster's factory sets `evaluation.controlPercent: 50`, `treatmentModel: <alias>`, and `treatmentRoles: [implementer]`: one variable (`evaluation.go:236-245`). The rule is written into the ai-native-ref runbook before the first task. It runs to 30 ended tasks per arm or 6 weeks, whichever comes first. The treatment wins only if all of these hold: its merge share is at least the control's minus 5 points; its USD per merged PR is at most 0.8 × the control's; it has no more reverts than the control plus 1; and its review-finding acceptance is no lower than the control's minus 10 points, where both arms have ≥ 20 resolved findings. Otherwise the control stays. It is directional, not a statistical gate. The owner may override, and the ledger records it | The Gemini spec's frozen directional rule (2026-11-25, §3) and its 30+30 cohort (G11 a); Warp's benchmarks. The November paired trial "stopped without a verdict" (`status.md:342`): the stop rule is fixed in advance so this one cannot |

## Observability

Instruments are created under the old prefixes and served as `maku_*` (`metrics.MakuName`). All
labels are closed sets or config-bounded repositories. No label carries a check name, a fingerprint,
a lesson id or text.

| Served as | Type | Labels | Emitted by |
|---|---|---|---|
| `maku_rooms_review_check_passes_total` | counter | `result` (`findings`, `clean`, `invalid`, `skipped`) | broker, on append of `review_findings` |
| `maku_rooms_review_findings_dropped_total` | counter | `why` (`off_diff`, `suppressed`) | broker, same append |
| `maku_factory_review_findings_total` | counter | `repository`, `severity`, `outcome` (`fixed`, `dismissed`, `ignored`, `closed`) | factory, at PR end (D22) |
| `maku_factory_review_check_reads_total` | counter | `repository`, `read` (`used`, `invalid`, `over_limit`, `unowned`) | factory, at pin, like `SteeringRead` (`fmetrics.go:1619`) |
| `maku_learning_inbox_items` | gauge | `repository`, `kind` (the eight kinds) | broker |
| `maku_factory_task_outcomes_total{outcome="no_op"}` | existing | | D14's `no_change` lands here |

The factory's task span gets `review_checks.selected` and `review_checks.findings`, both counts.
The `knowledge-upkeep` routine is metered as every routine is (yield breaker, `$/merged` on
`/routines`).

## Test plan

TDD, table-driven, stdlib `testing`, with fakes by boundary.

- `reviewcheck`: front matter (unknown key, bad name, oversize body, Cf character); directory scope
  (root, nested, a sibling not covered); `paths`; the 8 and 32 caps with order; fingerprint
  stability and change on line text.
- `reconciler`: the pin built only from a fake default-branch reader, never from head files;
  `review_check_path` holds in `arm` and `select`; **gate parity** with and without findings (D5);
  `/factory dismiss` grammar (fenced, edited, no reason, non-maintainer, author on a review-only
  task); fixed, dismissed, ignored and closed from fake heads; `Agent-Codifies` refused outside the
  brief's set; the reviewer brief lists the implementer's skills (D15).
- `envelope` and `mcp`: closed schemas, caps, harness-only listing, refusal of an unknown field.
- `store` (testcontainers Postgres): `review_check_pins` grants as `rooms_broker` and
  `rooms_retention`, and no `UPDATE` or `DELETE`.
- `summary`: the `skills` fold from recorded events; `reviewFindings` counts; goldens only for the
  rendered room card.
- `stages`: the new columns over fake Tasks; `USDPerMerged` with zero merged.
- `upkeep`: the `knowledge` probe starts nothing on an empty inbox and one task otherwise.
- Harness (`images/maku-harness/tests`): `decide()` → `no_change` only with no commit and one
  continuation already sent, never with a commit; `review_passes` input fencing, off-diff drop,
  suppression by fingerprint, budget skip, and degradation with an older broker.
- e2e on k3d with the GitHub stub (`hack/e2e-stub`): one check file, one review with a finding,
  `/factory dismiss`, a second head with no re-raise, a fix that counts `fixed`.

## Rollout

Each slice is one mergeable PR with its reader pages (`use/workflow/merging.md`, a new
`use/workflow/review-checks.md`, `use/learning/skills.md`, `use/learning/lessons.md`,
`reference/metrics.md`, `reference/cli.md`, `operate/upgrading.md`).

| # | Slice | Size | Needs |
|---|---|---|---|
| 1 | Skills feedback: D13 fold, D14 `no_change`, D15 reviewer line | S | |
| 2 | Prove run skills live (D16): the runbook, then the status row | S, mostly ops | 1 |
| 3 | Review checks read, pinned and held: `reviewcheck`, pin route and migration, `review_check_path`, `review_checks_pinned` | M | |
| 4 | Passes and findings: harness `review_passes`, `room_review_*`, room card, PR comment | M | 3 |
| 5 | Dismiss and outcomes of findings: `/factory dismiss`, D9, D22 counter | S–M | 4 |
| 6 | `maku outcomes` and the two panels (D19–D21) | S | the approval spec's tally for D21's column; 5 for the findings column |
| 7 | Knowledge inbox (D17) and the `/learning` Inbox tab | M | 5 for `check_noisy` |
| 8 | `knowledge` probe and `knowledge-upkeep` routine (D18) | M | 7 |
| 9 | Trial (D23): config on the reference cluster, then the verdict in the ledger | ops | 6 |

## Assumed, not put to the owner

| # | Assumption or open question | Recommendation |
|---|---|---|
| Q1 | A workflow without a reviewer stage (`quick`) runs no checks | Yes. Checks ride on the reviewer stage; the size-aware spec decides when a reviewer runs |
| Q2 | `reviewChecks.autofix` (Bugbot Autofix: a `high` finding starts a revision) | Not in v1. Revisit when acceptance on `high` exceeds 60% over 50 findings |
| Q3 | Inline review comments on the diff instead of one comment per head | One comment per head in v1: it reuses `verdictpost`, and inline comments read as a GitHub review |
| Q4 | `.agents/checks/` stays in the run's checkout (unlike skills, D29), so the implementer may follow the criteria | Yes. Unlike a skill, a check has no script to copy, and it is enforced from the default branch anyway |
| Q5 | Which alias D23 trials | The owner picks. The spec fixes the rule, not the model. A standard-tier provider alias whose gateway backend is live on the reference cluster, on OpenHands if it is Vertex (`config.go:1684`) |
| Q6 | The config-as-code spec's schema publication covers `.agents/checks/*.md` front matter | Yes, once that spec lands. Until then validation errors appear in the room and on `/learning` |
| Q7 | A lesson could be codified into a check as well as a steering note | Later, once `check_noisy` and acceptance show checks are worth it |
| Q8 | D9's "line changed" can credit an unrelated edit | Accept, document it, and show per-check numbers so a maintainer can read them with that in mind |
