# Zero-config file-hotspot and past-incident hints: implementation plan

**Spec:** [`docs/superpowers/specs/2026-11-29-file-hotspot-hints-design.md`](../specs/2026-11-29-file-hotspot-hints-design.md)
(Decisions Q1–Q6).

**Goal:** Build a zero-config, in-memory cached trouble index (`internal/factory/hotspots`) over
existing `Task` CRs and bounded GitHub failure signals (non-drill reverts, monitor regressions,
follow-ups, `factory/wrong`, RunLore fixes), inject bounded `FILE-HISTORY-<nonce>` context into
`ReviewerBrief`/`ForeignReviewerBrief`, and append a crisp 1–3 line advisory callout on maintainer
PR hand-offs — completely silent when there is no file overlap, with zero new CRDs or gate refusals.

**Architecture summary:**
- **Package `internal/factory/hotspots`:** pure matching, ranking, sanitization, fencing (`≤ 2 KiB`),
  and thread-safe 15-minute per-repository cache (≤ 50 trouble PRs per repo, 90-day lookback, fail-open).
  Enforces strict data-class separation (`public` runs/comments never see internal RunLore prose).
- **Reviewer integration (`internal/factory/reconciler`):** `startVerifier` and `startForeignReview`
  in `team.go` pass overlapping matches into `ReviewerBrief` and `ForeignReviewerBrief` (`text.go`),
  fitted inside the 16 KiB `MaxTextCeiling` after acceptance checks and steering notes.
- **Hand-off narration (`internal/factory/narrate`):** `narrate.WithHotspots` appends at most 3 factual
  bullet lines (path, outcome, `#PR`, age — zero quoted comment prose) before `r.withRecord` appends
  the hidden `agent-factory-decision` marker in `merge.go` and on `ReviewPosted` in `team.go`.

---

## Task 1: Core trouble index, matcher, sanitization, and cache (`internal/factory/hotspots`)

**Files:**
- Create: `internal/factory/hotspots/hotspots.go`, `internal/factory/hotspots/hotspots_test.go`
- Create: `internal/factory/hotspots/cache.go`, `internal/factory/hotspots/cache_test.go`
- Create: `internal/factory/hotspots/format.go`, `internal/factory/hotspots/format_test.go`

**Steps:**
1. Write failing tests in `internal/factory/hotspots/hotspots_test.go`:
   - Collects trouble records from in-cluster `Task` CRs (`Reverted` excluding drills,
     `status.monitor.verdict == "regression"`, `source.kind == "runlore"` fix/persisting tasks) and
     GitHub sources (`RevertRecords` excluding `factory/drill`, `PullsWithLabel("factory/monitor:regression")`,
     `PullsWithLabel("factory/wrong")`, `factory/follow-up-of:#*`).
   - Deduplicates records for the same PR keeping the highest-severity `Kind`, respects the 90-day
     `HotspotWindow`, and caps cached trouble PRs at 50 per repository.
   - `Match(records, touched, currentPR, dataClass)`:
     - Excludes `currentPR` (no self-matching).
     - Matches exact paths including both sides of renames.
     - Drops `InternalOnly` records when `dataClass != "internal"`.
     - Ranks `(reverted, wrong_call, regression)` > `runlore_fix` > `follow_up`, newest first,
       capped at `MaxMatches = 5`.
   - Maintainer comment extraction ignores non-maintainers (`!IsMaintainer(c.Author)`).
2. Write failing tests in `internal/factory/hotspots/format_test.go`:
   - `FormatBrief(matches, nonce)` returns `""` when `len(matches) == 0`.
   - Wraps non-empty matches in `FILE-HISTORY-<nonce>` ... `END FILE-HISTORY-<nonce>`, runs
     `sanitize.Text`, strips nonce and homoglyph `FILE-HISTORY` fence look-alikes, line-quotes
     titles and maintainer notes with `> `, and caps output at `MaxHotspotBytes` (2 KiB) on valid
     UTF-8 rune boundaries.
   - `FormatCallout(matches, now)` returns `""` when empty, renders at most 3 factual bullets
     (`path`, outcome word, `#PR`, relative age) + overflow line (`+N more`), and never includes
     free-form comment prose or `InternalOnly` records.
3. Write failing tests in `internal/factory/hotspots/cache_test.go`:
   - Returns cached snapshot within `CacheTTL` (15m) with zero extra GitHub calls; refreshes after
     expiry using injectable `now`.
   - Degrades gracefully (fail-open) on GitHub or `Merger` errors, logging a warning and returning
     any in-cluster `Task` records or empty slice without blocking callers.
4. Implement `hotspots.go`, `cache.go`, and `format.go` (defining minimal consumer interfaces
   `ForgeSource` and `MergerSource` in `internal/factory/hotspots`).
5. Verify: `go test -race -count=1 ./internal/factory/hotspots/...`

---

## Task 2: Reviewer brief injection (`text.go`, `team.go`)

**Files:**
- Modify: `internal/factory/reconciler/text.go`, `internal/factory/reconciler/text_test.go`
- Modify: `internal/factory/reconciler/team.go`, `internal/factory/reconciler/roles_test.go`
- Modify: `internal/factory/reconciler/reconciler.go`

**Steps:**
1. Write failing tests in `internal/factory/reconciler/text_test.go`:
   - `ReviewerBrief` and `ForeignReviewerBrief` produce byte-for-byte identical output when `matches`
     is empty (zero prompt drift on ordinary PRs).
   - When `matches` is non-empty, the brief includes `FILE-HISTORY-<nonce>` and the one-line reviewer
     instruction referencing `FILE-HISTORY`, while keeping the combined brief strictly under
     `MaxTextCeiling` (16 KiB) and never truncating `REVIEW-CHECKS` ahead of `FILE-HISTORY`.
   - Public tasks never receive `InternalOnly` RunLore matches; internal tasks may receive them.
2. Write failing tests in `internal/factory/reconciler/roles_test.go`:
   - `startVerifier` (built-in reviewer) and `startForeignReview` query the reconciler's
     `hotspots.Cache` against the PR's changed files (`PullFiles`), attach overlapping matches, and
     still start the reviewer normally if the hotspot lookup fails (fail-open).
3. Wire `*hotspots.Cache` on `Reconciler` (`reconciler.go`, lazily initialized with `r.Now`),
   add optional `hotspots` parameter / helper on `ReviewerBrief` and `ForeignReviewerBrief` (`text.go`),
   and populate from `team.go`.
4. Verify: `go test -race -count=1 ./internal/factory/reconciler/...`

---

## Task 3: Maintainer PR hand-off callout (`narrate.go`, `merge.go`, `team.go`)

**Files:**
- Modify: `internal/factory/narrate/narrate.go`, `internal/factory/narrate/narrate_test.go`
- Modify: `internal/factory/reconciler/merge.go`, `internal/factory/reconciler/team.go`
- Modify: `internal/factory/reconciler/merge_test.go` (or existing gate/hand-off test file)

**Steps:**
1. Write failing tests in `internal/factory/narrate/narrate_test.go`:
   - `WithHotspots(ev, matches, now)` is a no-op when `matches` is empty.
   - Appends the 1–3 line `**Recent file history:**` block cleanly to `WaitingForHuman`,
     `WaitingForApproval`, `WouldArm`, and `ReviewPosted`, excluding any `InternalOnly` record and
     never altering `ev.Key` or `ev.Class`.
   - Calling `r.withRecord` *after* `WithHotspots` preserves the hidden `agent-factory-decision`
     comment line so `internal/factory/evidence` parses it identically.
2. Write failing tests in `internal/factory/reconciler`:
   - A PR touching a recently reverted file gets the advisory callout on its hand-off comment.
   - A live `MergePolicy` touching a recently reverted file still arms normally (advisory-only
     invariant Q3 — zero gate refusal added).
3. Implement `narrate.WithHotspots` and call it before `r.withRecord` on PR hand-off events in
   `internal/factory/reconciler/merge.go` and on `ReviewPosted` in `internal/factory/reconciler/team.go`,
   reusing the already-read `ArmInputs.Stats` / `PullFiles` paths so no extra diff read occurs.
4. Verify: `go test -race -count=1 ./internal/factory/narrate/... ./internal/factory/evidence/... ./internal/factory/reconciler/...`

---

## Task 4: Observability metrics and operator docs

**Files:**
- Modify: `internal/factory/fmetrics/fmetrics.go`, `internal/factory/fmetrics/fmetrics_test.go`
- Modify: `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/team.go`,
  `internal/factory/reconciler/merge.go`
- Modify: `website/content/docs/concepts/roles.md`, `website/content/docs/reference/metrics.md`

**Steps:**
1. Write failing tests in `internal/factory/fmetrics/fmetrics_test.go`:
   - `HotspotHint(ctx, repo, surface, outcome)` and `HotspotIndexRead(ctx, repo, outcome)` register
     under `agent_factory_*` in Go and export as `maku_factory_hotspot_hints_total` and
     `maku_factory_hotspot_index_reads_total` via `metrics.MakuName` with bounded label enums.
2. Add the two counters to `fmetrics.Set`, wire them in `hotspots.Cache` and reconciler call sites,
   and document the new metrics and reviewer/hand-off behavior in `roles.md` and `metrics.md`.
3. Verify:
   - `go test -race -count=1 ./internal/factory/fmetrics/... ./internal/factory/hotspots/... ./internal/factory/reconciler/...`
   - `task check`
