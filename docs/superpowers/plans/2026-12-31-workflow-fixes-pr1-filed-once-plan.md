# A Plan Is Filed Once Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** However often Start is pressed, and from wherever, each issue of a plan is filed once.

**Architecture:** The broker keeps one row for each slice of a stored handoff: written before it asks GitHub, and given its issue number after. The web form, a coding agent and `maku start` all read those rows, so a second start files only what is missing. A slice that was tried and has no number may be on GitHub all the same, so its issue is looked for before it is filed again.

**Tech Stack:** Go, Postgres with Atlas migrations, GitHub's REST API as a GitHub App, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 1, fault F9, decision WS11. This is pull request 1 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d`, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- SQL lives only in `internal/store`, with parameters. A migration never widens a grant on `events` and never disables row-level security.
- The factory starts a task only against a start record that the broker wrote for an issue it filed itself. A number that a caller names never becomes one.
- Logs hold ids, never a title, a body or a token.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "2 of 3 issues are filed: #101 and #102. GitHub did not take the next one. Start again to file the rest."
  - "This plan is already being started. Open it again in a moment."
  - "plan_filed: this plan is filed as #101, #102 and #103 and can no longer change: send a new one"
  - "plan_filed: 2 of 3 issues are filed: #101 and #102. This plan can no longer change: start it to file the rest, or send a new one"
  - In a coding agent's form: "2 of 3 issues are filed: #101 and #102. File the rest on acme/api?"
  - "This plan is filed already: #101, #102 and #103. Nothing was filed again."
  - On the page: "2 of 3 issues are filed: #101 and #102.", "This plan is filed: …", "GitHub did not take the next issue.", and the button "File the rest"

## One press of Start

```mermaid
flowchart TD
  press["Start is pressed"] --> each["For each slice, in order"]
  each --> filed{"Is it filed?"}
  filed -->|yes| next["Keep its issue, go on"]
  filed -->|no| claim{"Does another press hold it?"}
  claim -->|yes| running["This plan is already being started"]
  claim -->|no| tried{"Was it tried before?"}
  tried -->|no| file["File it"]
  tried -->|yes| look{"Is its issue on GitHub?"}
  look -->|no| file
  look -->|yes| record["Record the issue"]
  file -->|GitHub answers| record
  file -->|no answer| stop["Let go of the slice, and say what is filed"]
  record --> next
```

## File map

| File | Responsible for |
|---|---|
| `internal/store/migrations/20261231120000_handoff_slices.sql` | The table `handoff_slices`, its grant and its policy |
| `internal/store/handoffslices.go` (new) | Its five statements: what is filed, claim, let go, record |
| `internal/store/handoffs.go` | A start's record and its slice's issue become one write |
| `internal/humanapi/handofffiled.go` (new) | One press of Start on a checked plan, and everything it says |
| `internal/humanapi/handoff.go` | The check says what is filed; a filed plan no longer changes; the start loop calls the new file |
| `internal/humanapi/mcpstart.go` | A coding agent's `start` on a filed plan answers with its issues, without a form; on a partly filed one the form asks about the rest only |
| `internal/github/app.go`, `internal/app/access.go` | Finding the App's own issue by title |
| `internal/humanapi/server.go` | The route `POST /api/handoffs/{id}/filed` |
| `internal/maku/client.go`, `internal/maku/issuefile.go`, `internal/app/maku.go` | `maku start` asks what is filed, files the rest and tells the broker |
| `web/src/newtask.ts` | The form shows what is filed, and "File the rest" |
| `web/test/class-card.test.ts` | Two tests that fail since the new year |

## Task 1: The store keeps which slices are filed

**Files:**
- Create: `internal/store/migrations/20261231120000_handoff_slices.sql`, `internal/store/handoffslices.go`
- Modify: `internal/store/handoffs.go`, `internal/store/migrations/kustomization.yaml`, `internal/store/migrations/atlas.sum` (generated), `website/content/docs/reference/room-log.md`
- Test: `internal/store/handoffslices_test.go` (new), `internal/store/migrations/embed_test.go`

**Interfaces:**
- Consumes: `store.HandoffStart`, `(*Store).RecordHandoffStart`, the table `handoffs`
- Produces:
  - `type FiledSlice struct{ Slice, Issue int }`
  - `(*Store).FiledSlices(ctx context.Context, handoff string) ([]FiledSlice, error)`
  - `(*Store).ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error)`: `since` is when the slice was first tried, zero for a first try
  - `(*Store).ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error`
  - `(*Store).RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error`: a slice keeps its first issue
  - `HandoffStart.Slice int`: `RecordHandoffStart` also gives that slice its issue, in the same transaction

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/store/handoffslices_test.go
@@ -0,0 +1,103 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package store
+
+import (
+	"encoding/json"
+	"slices"
+	"testing"
+	"time"
+)
+
+// A slice is filed by one caller at a time, keeps its first issue, and goes with its handoff.
+func TestHandoffSlicesAreFiledOnce(t *testing.T) {
+	ctx := t.Context()
+	s, _, retention, _ := open(t)
+	now := time.Now().UTC().Truncate(time.Microsecond)
+	const id = "abcdefghijklmnopqrstuvwx27"
+	put := func(expires time.Time) {
+		t.Helper()
+		if err := s.PutHandoff(ctx, Handoff{ID: id, Principal: "human:alice", Args: json.RawMessage(`{}`), Plan: json.RawMessage(`{}`),
+			Hash: "sha256:7777777777777777777777777777777777777777777777777777777777777777", CreatedAt: now, ExpiresAt: expires}); err != nil {
+			t.Fatal(err)
+		}
+	}
+	put(now.Add(time.Hour))
+	until := now.Add(31 * time.Second)
+	claim := func(slice int, at time.Time) (time.Time, bool) {
+		t.Helper()
+		since, ok, err := s.ClaimHandoffSlice(ctx, id, slice, at, at.Add(30*time.Second))
+		if err != nil {
+			t.Fatal(err)
+		}
+		return since, ok
+	}
+
+	// A first try is one whatever the clock's precision: Postgres keeps microseconds.
+	if since, ok := claim(1, now.Add(300*time.Nanosecond)); !ok || !since.IsZero() {
+		t.Fatalf("the first claim = %v %v, want no earlier try and true", since, ok)
+	}
+	if _, ok := claim(1, now.Add(time.Second)); ok {
+		t.Fatal("two callers hold one slice")
+	}
+	if since, ok := claim(1, until); !ok || !since.Equal(now) {
+		t.Fatalf("a claim that lapsed = %v %v, want the first try's time and true", since, ok)
+	}
+	later := until.Add(time.Second)
+	if err := s.ReleaseHandoffSlice(ctx, id, 1, later); err != nil {
+		t.Fatal(err)
+	}
+	if since, ok := claim(1, later); !ok || !since.Equal(now) {
+		t.Fatalf("a released slice = %v %v, want the first try's time and true", since, ok)
+	}
+
+	// Filed through the App: the start's record and the slice's issue are one write.
+	start := HandoffStart{Repository: "Smana/Maku", Issue: 101, Slice: 1, Handoff: id, Principal: "human:alice", Sub: "alice", Login: "Smana",
+		StartedAt: later, ExpiresAt: later.Add(HandoffStartTTL)}
+	if err := s.RecordHandoffStart(ctx, start); err != nil {
+		t.Fatal(err)
+	}
+	if _, ok := claim(1, later.Add(time.Hour)); ok {
+		t.Fatal("a filed slice was claimed again")
+	}
+	// Filed by the developer's own gh, and told twice: the first issue stays.
+	for _, issue := range []int{102, 999} {
+		if err := s.RecordHandoffSlice(ctx, id, 2, issue, later); err != nil {
+			t.Fatal(err)
+		}
+	}
+	// A start the database refuses gives its slice no issue.
+	if _, ok := claim(3, later); !ok {
+		t.Fatal("slice 3 was not claimed")
+	}
+	again := start
+	again.Slice = 3
+	if err := s.RecordHandoffStart(ctx, again); err == nil {
+		t.Fatal("one issue has two start records")
+	}
+
+	put(now.Add(time.Hour)) // as every check of the plan does
+	got, err := s.FiledSlices(ctx, id)
+	if err != nil {
+		t.Fatal(err)
+	}
+	if want := []FiledSlice{{1, 101}, {2, 102}}; !slices.Equal(got, want) {
+		t.Fatalf("filed = %+v, want %+v", got, want)
+	}
+	if none, err := s.FiledSlices(ctx, "another"); err != nil || len(none) != 0 {
+		t.Fatalf("another handoff has filed slices %v, %v", none, err)
+	}
+
+	r, err := Open(ctx, retention, RoleRetention)
+	if err != nil {
+		t.Fatal(err)
+	}
+	defer r.Close()
+	put(now.Add(-time.Minute))
+	if _, err := r.PruneHandoffs(ctx, now); err != nil {
+		t.Fatal(err)
+	}
+	if left, err := s.FiledSlices(ctx, id); err != nil || len(left) != 0 {
+		t.Fatalf("a pruned handoff left slices %v, %v", left, err)
+	}
+}
--- a/internal/store/migrations/embed_test.go
+++ b/internal/store/migrations/embed_test.go
@@ -66,12 +66,13 @@ func TestEmbeddedMigrationCatalog(t *testing.T) {
 		"20261229073000_advice_readiness.sql",
 		"20261229080000_advice_fixes.sql",
 		"20261229120000_advice_dm.sql",
+		"20261231120000_handoff_slices.sql",
 	}
 	if !slices.Equal(names, wantNames) {
 		t.Fatalf("files = %q, want %q", names, wantNames)
 	}
-	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20261229120000" {
-		t.Fatalf("versions = %q, want sorted 20260927120000 through 20261229120000", versions)
+	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20261231120000" {
+		t.Fatalf("versions = %q, want sorted 20260927120000 through 20261231120000", versions)
 	}
 	// The txmode-none files are the ones with CREATE INDEX CONCURRENTLY; a change here changes how
 	// they are applied.
````

- [ ] **Step 2: See them fail**

The store tests start a real Postgres in a container, so Docker must run.

```bash
go test ./internal/store -run TestHandoffSlicesAreFiledOnce -count=1
```

Expected: the build fails with `s.ClaimHandoffSlice undefined (type *Store has no field or method ClaimHandoffSlice)`.

- [ ] **Step 3: Write the migration and the statements**

````diff
--- a/internal/store/handoffs.go
+++ b/internal/store/handoffs.go
@@ -82,28 +82,42 @@ const HandoffStartTTL = 7 * 24 * time.Hour
 
 // HandoffStart is the broker's record of a web New task start (broker-confirmed handoff): handoff
 // Handoff filed issue Issue on Repository through the factory App, for Principal (ZITADEL Sub),
-// whose linked GitHub login was Login, with Labels, at StartedAt. Repository is lower-cased.
+// whose linked GitHub login was Login, with Labels, at StartedAt. Repository is lower-cased. Slice is the
+// plan's slice the issue was filed for, 0 when unknown; it is kept with the handoff, not in this record.
 type HandoffStart struct {
 	Repository           string
-	Issue                int
+	Issue, Slice         int
 	Handoff, Principal   string
 	Sub, Login           string
 	Labels               []string
 	StartedAt, ExpiresAt time.Time
 }
 
-// RecordHandoffStart inserts h; a second record for the same issue is refused, never replaced.
+// RecordHandoffStart inserts h and, for a known slice, gives the slice its issue, both or neither. A
+// second record for the same issue is refused, never replaced.
 func (s *Store) RecordHandoffStart(ctx context.Context, h HandoffStart) error {
 	labels := h.Labels
 	if labels == nil {
 		labels = []string{}
 	}
-	_, err := s.pool.Exec(ctx, `INSERT INTO handoff_starts (repository, issue, handoff, principal, sub, login, labels, started_at, expires_at)
-		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
-		strings.ToLower(h.Repository), h.Issue, h.Handoff, h.Principal, h.Sub, h.Login, labels, h.StartedAt.UTC(), h.ExpiresAt.UTC())
+	tx, err := s.pool.Begin(ctx)
 	if err != nil {
 		return fmt.Errorf("store: record handoff start: %w", err)
 	}
+	defer func() { _ = tx.Rollback(ctx) }()
+	if _, err := tx.Exec(ctx, `INSERT INTO handoff_starts (repository, issue, handoff, principal, sub, login, labels, started_at, expires_at)
+		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
+		strings.ToLower(h.Repository), h.Issue, h.Handoff, h.Principal, h.Sub, h.Login, labels, h.StartedAt.UTC(), h.ExpiresAt.UTC()); err != nil {
+		return fmt.Errorf("store: record handoff start: %w", err)
+	}
+	if h.Slice > 0 {
+		if err := recordSlice(ctx, tx, h.Handoff, h.Slice, h.Issue, h.StartedAt); err != nil {
+			return fmt.Errorf("store: record handoff start: %w", err)
+		}
+	}
+	if err := tx.Commit(ctx); err != nil {
+		return fmt.Errorf("store: record handoff start: %w", err)
+	}
 	return nil
 }
 
new file mode 100644
--- /dev/null
+++ b/internal/store/handoffslices.go
@@ -0,0 +1,81 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package store
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"time"
+
+	"github.com/jackc/pgx/v5"
+	"github.com/jackc/pgx/v5/pgconn"
+)
+
+// FiledSlice is one slice of a stored handoff and the GitHub issue it was filed as. It goes with the
+// handoff.
+type FiledSlice struct{ Slice, Issue int }
+
+// FiledSlices are the slices of handoff that are filed, in order.
+func (s *Store) FiledSlices(ctx context.Context, handoff string) ([]FiledSlice, error) {
+	rows, err := s.pool.Query(ctx, `SELECT slice, issue FROM handoff_slices WHERE handoff = $1 AND issue IS NOT NULL ORDER BY slice`, handoff)
+	if err != nil {
+		return nil, fmt.Errorf("store: filed slices: %w", err)
+	}
+	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FiledSlice])
+	if err != nil {
+		return nil, fmt.Errorf("store: filed slices: %w", err)
+	}
+	return out, nil
+}
+
+// ClaimHandoffSlice takes one slice for the caller alone until until, before it asks GitHub for the
+// issue. ok is false while another caller holds it, and once it is filed. since is zero on a slice's
+// first try, and else when that was: it got no number, and may have filed the issue all the same.
+func (s *Store) ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error) {
+	var again bool
+	err = s.pool.QueryRow(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, tried_at, claimed_until)
+		VALUES ($1, $2, $3, $4)
+		ON CONFLICT (handoff, slice) DO UPDATE SET claimed_until = EXCLUDED.claimed_until
+			WHERE h.issue IS NULL AND h.claimed_until <= EXCLUDED.tried_at
+		RETURNING tried_at, xmax <> 0`, handoff, slice, now.UTC(), until.UTC()).Scan(&since, &again) // xmax <> 0 is true on UPDATE even on a same-microsecond release+reclaim
+	switch {
+	case errors.Is(err, pgx.ErrNoRows):
+		return time.Time{}, false, nil
+	case err != nil:
+		return time.Time{}, false, fmt.Errorf("store: claim handoff slice: %w", err)
+	case !again:
+		return time.Time{}, true, nil
+	}
+	return since.UTC(), true, nil
+}
+
+// ReleaseHandoffSlice ends a claim that filed nothing, so the next try need not wait for it to lapse.
+func (s *Store) ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error {
+	if _, err := s.pool.Exec(ctx, `UPDATE handoff_slices SET claimed_until = $3 WHERE handoff = $1 AND slice = $2 AND issue IS NULL`,
+		handoff, slice, now.UTC()); err != nil {
+		return fmt.Errorf("store: release handoff slice: %w", err)
+	}
+	return nil
+}
+
+// RecordHandoffSlice gives slice its issue, whoever filed it. A slice keeps its first issue.
+func (s *Store) RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error {
+	if err := recordSlice(ctx, s.pool, handoff, slice, issue, now); err != nil {
+		return fmt.Errorf("store: record handoff slice: %w", err)
+	}
+	return nil
+}
+
+// execer is a pool or a transaction.
+type execer interface {
+	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
+}
+
+func recordSlice(ctx context.Context, db execer, handoff string, slice, issue int, now time.Time) error {
+	_, err := db.Exec(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, issue, tried_at, claimed_until)
+		VALUES ($1, $2, $3, $4, $4)
+		ON CONFLICT (handoff, slice) DO UPDATE SET issue = EXCLUDED.issue WHERE h.issue IS NULL`,
+		handoff, slice, issue, now.UTC())
+	return err
+}
new file mode 100644
--- /dev/null
+++ b/internal/store/migrations/20261231120000_handoff_slices.sql
@@ -0,0 +1,15 @@
+-- A plan is filed once. One row per slice of a stored handoff: written before GitHub is asked for the
+-- slice's issue, and given its number once it is filed, so a second Start files only what is missing.
+-- One press at a time files a slice, until claimed_until. A row goes with its handoff.
+CREATE TABLE handoff_slices (
+  handoff       text        NOT NULL REFERENCES handoffs (id) ON DELETE CASCADE,
+  slice         integer     NOT NULL CHECK (slice BETWEEN 1 AND 100),
+  issue         integer     CHECK (issue > 0),
+  tried_at      timestamptz NOT NULL,
+  claimed_until timestamptz NOT NULL,
+  PRIMARY KEY (handoff, slice)
+);
+
+GRANT SELECT, INSERT, UPDATE ON handoff_slices TO rooms_broker;
+ALTER TABLE handoff_slices ENABLE ROW LEVEL SECURITY;
+CREATE POLICY broker_handoff_slices ON handoff_slices FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
--- a/internal/store/migrations/kustomization.yaml
+++ b/internal/store/migrations/kustomization.yaml
@@ -54,6 +54,7 @@ configMapGenerator:
       - ./20261229073000_advice_readiness.sql
       - ./20261229080000_advice_fixes.sql
       - ./20261229120000_advice_dm.sql
+      - ./20261231120000_handoff_slices.sql
       - atlas.sum
     options:
       disableNameSuffixHash: true
````

`atlas.sum` is generated. Make it with:

```bash
atlas migrate hash --dir file://internal/store/migrations
atlas migrate validate --dir file://internal/store/migrations
```

- [ ] **Step 4: Say it in the reference**

````diff
--- a/website/content/docs/reference/room-log.md
+++ b/website/content/docs/reference/room-log.md
@@ -243,6 +243,7 @@ and applies only if `UPDATE rooms … WHERE driver_epoch = $epoch` matches.
 | `20261229073000_advice_readiness.sql` | Adds `advice_readiness_dismissals` (per-maintainer dismissal of a repository's day-one setup checks) with RLS |
 | `20261229080000_advice_fixes.sql` | Adds `advice_answers.repository` (indexed for 30-day per-repository pain counts) and `advice_fixes` (anonymous per-repository recurring-pain fixes and 30-day before/after impact counts; no person column) with RLS and 90-day retention of dismissed rows |
 | `20261229120000_advice_dm.sql` | Adds `advice_prefs.dm_at` to rate-limit recommendation Slack DMs to at most once a day per person |
+| `20261231120000_handoff_slices.sql` | Adds `handoff_slices`: which issues of a stored handoff are filed, so a plan is filed once however often it is started. A row goes with its handoff |
 
 **`atlas.sum` must match the directory.** It is a checksum of every migration file and of their
 order. Atlas refuses to apply a directory whose files do not match it, which catches a migration
````

- [ ] **Step 5: See them pass**

```bash
go test ./internal/store -run 'Handoff' -count=1
go test ./internal/store/migrations -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/store website/content/docs/reference/room-log.md
git commit -m "feat(store): keep which slices of a handoff are filed"
```

## Task 2: A plan is filed once

**Files:**
- Create: `internal/humanapi/handofffiled.go`
- Modify: `internal/humanapi/handoff.go`, `internal/humanapi/mcpstart.go`
- Test: `internal/humanapi/handofffiled_test.go` (new), `internal/humanapi/handoff_test.go`, `internal/humanapi/handoff_draft_test.go`

**Interfaces:**
- Consumes: task 1's `FiledSlices`, `ClaimHandoffSlice`, `ReleaseHandoffSlice`, `HandoffStart.Slice`
- Produces:
  - `HandoffStartRecorder` gains `FiledSlices`, `ClaimHandoffSlice` and `ReleaseHandoffSlice`, with the store's signatures
  - `type handoffFiled struct{ Index, Issue int; URL string }`, in JSON `{index, issue, url}`; the check's answer and the handoff's gain `filed`, a list of them
  - `type planStart struct{ id string; by authn.Principal; login string; draft handoffDraft; toFile []intake.Issue; filed map[int]int }`
  - `(s *Server) filedIssues(ctx context.Context, id, repository string) ([]handoffFiled, error)`
  - `(s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal)`
  - `slicesToFile(draft handoffDraft, plan intake.Plan) []intake.Issue`, `issueRefs(filed []handoffFiled) string`, `filedCount(filed []handoffFiled, all int) string`, `issueURL(repository string, n int) string`
  - Refusals: `start_failed` (503), `start_unrecorded` (503), `start_running` (409), `plan_filed` (409)

- [ ] **Step 1: Write the failing tests**

The fake recorder in `handoff_test.go` follows the rules of the store's statements, so a test sees the same claims as a real broker.

````diff
--- a/internal/humanapi/handoff_draft_test.go
+++ b/internal/humanapi/handoff_draft_test.go
@@ -303,6 +303,9 @@ func TestHandoffStartRouteFilesWholePlanInOrder(t *testing.T) {
 	off := false
 	e.srv.WholePlans = &off
 	starter.reqs, starts.recs = nil, nil
+	if cRec = post("/api/handoffs", string(payload)); json.Unmarshal(cRec.Body.Bytes(), &created) != nil || !created.Ready {
+		t.Fatalf("second create = %d %s", cRec.Code, cRec.Body.String())
+	}
 	stOff := post("/api/handoffs/"+created.ID+"/start", `{}`)
 	if stOff.Code != http.StatusCreated {
 		t.Fatalf("start (wholePlans off) = %d %s", stOff.Code, stOff.Body.String())
--- a/internal/humanapi/handoff_test.go
+++ b/internal/humanapi/handoff_test.go
@@ -6,6 +6,7 @@ import (
 	"context"
 	"encoding/json"
 	"errors"
+	"maps"
 	"net/http"
 	"net/http/httptest"
 	"regexp"
@@ -488,9 +489,62 @@ type fakeIssueStarter struct {
 }
 
 type fakeHandoffStarts struct {
-	mu   sync.Mutex
-	recs []store.HandoffStart
-	err  error
+	mu     sync.Mutex
+	recs   []store.HandoffStart
+	err    error
+	slices map[string]map[int]*fakeSlice // by handoff, then slice
+}
+
+// fakeSlice is one handoff_slices row, by the rules of *store.Store's statements.
+type fakeSlice struct {
+	issue        int
+	tried, until time.Time
+}
+
+func (f *fakeHandoffStarts) slice(handoff string, n int) *fakeSlice {
+	if f.slices == nil {
+		f.slices = map[string]map[int]*fakeSlice{}
+	}
+	if f.slices[handoff] == nil {
+		f.slices[handoff] = map[int]*fakeSlice{}
+	}
+	return f.slices[handoff][n]
+}
+
+func (f *fakeHandoffStarts) FiledSlices(_ context.Context, handoff string) ([]store.FiledSlice, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	var out []store.FiledSlice
+	for _, n := range slices.Sorted(maps.Keys(f.slices[handoff])) {
+		if s := f.slices[handoff][n]; s.issue > 0 {
+			out = append(out, store.FiledSlice{Slice: n, Issue: s.issue})
+		}
+	}
+	return out, nil
+}
+
+func (f *fakeHandoffStarts) ClaimHandoffSlice(_ context.Context, handoff string, n int, now, until time.Time) (time.Time, bool, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	s := f.slice(handoff, n)
+	if s == nil {
+		f.slices[handoff][n] = &fakeSlice{tried: now, until: until}
+		return time.Time{}, true, nil
+	}
+	if s.issue > 0 || s.until.After(now) {
+		return time.Time{}, false, nil
+	}
+	s.until = until
+	return s.tried, true, nil
+}
+
+func (f *fakeHandoffStarts) ReleaseHandoffSlice(_ context.Context, handoff string, n int, now time.Time) error {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	if s := f.slice(handoff, n); s != nil && s.issue == 0 {
+		s.until = now
+	}
+	return nil
 }
 
 func (f *fakeHandoffStarts) RecordHandoffStart(_ context.Context, h store.HandoffStart) error {
@@ -500,6 +554,9 @@ func (f *fakeHandoffStarts) RecordHandoffStart(_ context.Context, h store.Handof
 		return f.err
 	}
 	f.recs = append(f.recs, h)
+	if s := f.slice(h.Handoff, h.Slice); s != nil && s.issue == 0 {
+		s.issue = h.Issue
+	}
 	return nil
 }
 
@@ -512,7 +569,7 @@ func (f *fakeIssueStarter) StartIssue(_ context.Context, req StartIssueRequest)
 	n := 100 + len(f.reqs)
 	return StartIssueResult{
 		Number: n,
-		URL:    "https://github.com/" + req.Repository + "/issues/101",
+		URL:    issueURL(req.Repository, n),
 	}, nil
 }
 
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handofffiled_test.go
@@ -0,0 +1,260 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"net/http"
+	"net/http/httptest"
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/fanout"
+)
+
+// appGitHub is GitHub as the App files on it, from #101: it runs wait, then takes the issue unless down
+// says it does not.
+type appGitHub struct {
+	fakeIssueStarter
+	wait func(title string)
+	down func(title string) bool
+}
+
+func (g *appGitHub) StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error) {
+	if g.wait != nil {
+		g.wait(req.Title)
+	}
+	if g.down != nil && g.down(req.Title) {
+		return StartIssueResult{}, errors.New("github is down")
+	}
+	return g.fakeIssueStarter.StartIssue(ctx, req)
+}
+
+// titles are the issues GitHub took, in order.
+func (g *appGitHub) titles() []string {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	out := make([]string, len(g.reqs))
+	for i, r := range g.reqs {
+		out[i] = r.Title
+	}
+	return out
+}
+
+// planRig is a broker with a plan that dev handed off, one slice per title, each waiting for the one
+// before.
+type planRig struct {
+	env
+	id     string
+	github *appGitHub
+	starts *fakeHandoffStarts
+}
+
+var threeSlices = []string{"intake: slice 1", "intake: slice 2", "intake: slice 3"}
+
+func newPlanRig(t *testing.T, titles ...string) planRig {
+	t.Helper()
+	r := planRig{github: &appGitHub{}, starts: &fakeHandoffStarts{}}
+	w := world(nil)
+	w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
+	r.env = setup(t, mcpDirectOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(newMemHandoffStore()),
+		w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
+			s.StartDefault, s.IssueStarter, s.HandoffStarts = true, r.github, r.starts
+		})
+	issues := make([]map[string]any, len(titles))
+	for i, title := range titles {
+		issues[i] = map[string]any{"title": title, "body": featureDraftBody}
+		if i > 0 {
+			issues[i]["dependsOn"] = []int{i}
+		}
+	}
+	plan, err := json.Marshal(map[string]any{"repository": "smana/ai-native-ref", "issues": issues})
+	if err != nil {
+		t.Fatal(err)
+	}
+	r.id = answer[handoffCreateResponse](t, r.post(t, "dev", "", string(plan)), http.StatusOK).ID
+	return r
+}
+
+// post asks for the plan's route as user: "/check", "/start", or "" for the handoff itself.
+func (r planRig) post(t *testing.T, user, route, body string) *httptest.ResponseRecorder {
+	path := "/api/handoffs"
+	if route != "" {
+		path += "/" + r.id + route
+	}
+	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
+	req.Header = header(user).Clone()
+	rec := httptest.NewRecorder()
+	r.srv.Routes().ServeHTTP(rec, req)
+	return rec
+}
+
+// start presses Start: the numbers of the plan's issues, or the refusal.
+func (r planRig) start(t *testing.T, status int) (issues []int, no refusalBody) {
+	t.Helper()
+	rec := r.post(t, "dev", "/start", `{}`)
+	if status != http.StatusCreated {
+		return nil, answer[refusalBody](t, rec, status)
+	}
+	started := answer[handoffStartResponse](t, rec, status)
+	for _, is := range started.Issues {
+		issues = append(issues, is.Issue)
+	}
+	return issues, no
+}
+
+func answer[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
+	t.Helper()
+	var out T
+	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != status {
+		t.Fatalf("answer = %d %s, want %d", rec.Code, rec.Body, status)
+	}
+	return out
+}
+
+type refusalBody struct{ Error, Message string }
+
+func TestAPlanIsFiledOnceHoweverOftenItIsStarted(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	r.github.down = func(title string) bool { return title == "intake: slice 3" }
+	_, no := r.start(t, http.StatusServiceUnavailable)
+	if want := "2 of 3 issues are filed: #101 and #102. GitHub did not take the next one. Start again to file the rest."; no.Error != "start_failed" || no.Message != want {
+		t.Fatalf("a start GitHub stopped says %+v, want %q", no, want)
+	}
+	checked := answer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
+	if want := []handoffFiled{{1, 101, "https://github.com/smana/ai-native-ref/issues/101"}, {2, 102, "https://github.com/smana/ai-native-ref/issues/102"}}; !slices.Equal(checked.Filed, want) {
+		t.Fatalf("the check says %+v is filed, want %+v", checked.Filed, want)
+	}
+
+	r.github.down = nil
+	for _, press := range []string{"after the failure", "after the success"} {
+		if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102, 103}) {
+			t.Fatalf("a press %s answers issues %v", press, got)
+		}
+	}
+	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
+		t.Fatalf("filed in all: %q", got)
+	}
+	if body := r.github.reqs[2].Body; !strings.Contains(body, "<!-- maku depends-on: #102 -->") {
+		t.Fatalf("the slice filed by the second press waits for nothing:\n%s", body)
+	}
+	if len(r.starts.recs) != 3 || r.starts.recs[2].Slice != 3 {
+		t.Fatalf("start records = %+v", r.starts.recs)
+	}
+}
+
+func TestTwoStartsAtOnceFileOnePlan(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	filing, goOn := make(chan struct{}), make(chan struct{})
+	r.github.wait = func(title string) {
+		if title == "intake: slice 1" {
+			close(filing)
+			<-goOn
+		}
+	}
+	first := make(chan *httptest.ResponseRecorder)
+	go func() { first <- r.post(t, "dev", "/start", `{}`) }()
+	<-filing
+	_, no := r.start(t, http.StatusConflict)
+	close(goOn)
+	if no.Error != "start_running" || no.Message != "This plan is already being started. Open it again in a moment." {
+		t.Fatalf("the second press says %+v", no)
+	}
+	if started := answer[handoffStartResponse](t, <-first, http.StatusCreated); len(started.Issues) != 3 {
+		t.Fatalf("the first press filed %+v", started.Issues)
+	}
+	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
+		t.Fatalf("filed in all: %q", got)
+	}
+}
+
+func TestAFiledPlanNoLongerChanges(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	r.start(t, http.StatusCreated)
+	for _, tc := range []struct{ name, route, body string }{
+		{"an answer", "", `{"id":"` + r.id + `","answer":"use the other flag"}`},
+		{"another workflow", "/check", `{"workflow":"careful"}`},
+		{"a plan first", "/check", `{"outcome":"plan-first"}`},
+	} {
+		no := answer[refusalBody](t, r.post(t, "dev", tc.route, tc.body), http.StatusConflict)
+		if want := "plan_filed: this plan is filed as #101, #102 and #103 and can no longer change: send a new one"; no.Error != "plan_filed" || no.Message != want {
+			t.Errorf("%s on a filed plan says %+v, want %q", tc.name, no, want)
+		}
+	}
+	if rec := r.post(t, "dev", "/check", `{"outcome":"change"}`); rec.Code != http.StatusOK {
+		t.Fatalf("a check that changes nothing = %d %s", rec.Code, rec.Body)
+	}
+}
+
+func TestAPartlyFiledPlanSaysHowToGoOn(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	r.github.down = func(title string) bool { return title == threeSlices[2] }
+	r.start(t, http.StatusServiceUnavailable)
+	no := answer[refusalBody](t, r.post(t, "dev", "/check", `{"workflow":"careful"}`), http.StatusConflict)
+	if want := "plan_filed: 2 of 3 issues are filed: #101 and #102. This plan can no longer change: start it to file the rest, or send a new one"; no.Message != want {
+		t.Fatalf("says %q, want %q", no.Message, want)
+	}
+}
+
+func TestAnAgentIsNotAskedAboutAFiledPlan(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	args := map[string]any{"id": r.id, "repository": "smana/ai-native-ref"}
+	dev := viaMCP("dev", "X-Test-Token", "tok-dev")
+	if got := call(t, r.env, dev, "start", args); got.isError || !strings.Contains(got.text, "nothing was filed") {
+		t.Fatalf("before the start: %+v", got)
+	}
+	r.start(t, http.StatusCreated)
+	got := call(t, r.env, dev, "start", args)
+	if got.isError || !strings.Contains(got.text, "This plan is filed already: #101, #102 and #103. Nothing was filed again.") {
+		t.Fatalf("on a filed plan: %+v", got)
+	}
+	if n := len(r.github.titles()); n != 3 {
+		t.Fatalf("filed %d issues, want 3", n)
+	}
+}
+
+// GitHub stopped at the third issue: the agent's form asks about the rest alone, with nothing left to choose.
+func TestAnAgentIsAskedAboutTheRestOfAPlan(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	r.github.down = func(title string) bool { return title == threeSlices[2] }
+	r.start(t, http.StatusServiceUnavailable)
+	r.github.down = nil
+	dev := viaMCP("dev", "X-Test-Token", "tok-dev")
+	start := func(answers map[string]any) (map[string]any, map[string]any) {
+		t.Helper()
+		in := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "smana/ai-native-ref"}}
+		if answers != nil {
+			in["inputResponses"] = map[string]any{"confirm": answers}
+		}
+		_, out := rpc28(t, r.env, dev, "tools/call", in, formCaps)
+		res, data, _ := result28(out)
+		return res, data
+	}
+	asked, _ := start(nil)
+	form, err := json.Marshal(asked["inputRequests"])
+	if err != nil || asked["resultType"] != "input_required" {
+		t.Fatalf("no form on a partly filed plan: %v %v", err, asked)
+	}
+	for _, want := range []string{"2 of 3 issues are filed: #101 and #102. File the rest on smana/ai-native-ref?", `"title":"File the rest"`} {
+		if !strings.Contains(string(form), want) {
+			t.Errorf("the form lacks %q:\n%s", want, form)
+		}
+	}
+	for _, settled := range []string{"plan_first", `"workflow"`} {
+		if strings.Contains(string(form), settled) {
+			t.Errorf("the form still offers %s:\n%s", settled, form)
+		}
+	}
+	if _, data := start(map[string]any{"action": "decline"}); data["filed"] != false || len(r.github.titles()) != 2 {
+		t.Fatalf("a declined form: %v, %d issues", data, len(r.github.titles()))
+	}
+	if _, data := start(map[string]any{"action": "accept", "content": map[string]any{"start": true}}); data["filed"] != true {
+		t.Fatalf("an accepted form: %v", data)
+	}
+	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
+		t.Fatalf("GitHub has %q", got)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/humanapi -run 'TestAPlanIsFiledOnce|TestTwoStarts|TestAFiledPlan|TestAPartlyFiledPlan|TestAnAgent' -count=1
```

Expected: the build fails with `undefined: handoffFiled` and `checked.Filed undefined`.

- [ ] **Step 3: Write the press of Start**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handofffiled.go
@@ -0,0 +1,213 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"fmt"
+	"math"
+	"net/http"
+	"slices"
+	"strings"
+	"time"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/intake"
+	"github.com/Smana/maku/internal/store"
+)
+
+// startLease is how long one press holds the slice it files. It outlasts the request (mcpTimeout), so
+// a broker that dies in the middle holds the next press back for this long at most.
+const startLease = mcpTimeout + 5*time.Second
+
+// releaseWait bounds the write that ends a claim.
+const releaseWait = 3 * time.Second
+
+// The reasons a start stops for, and a change to a plan that has filed issues.
+const (
+	startFailed     = "start_failed"     // GitHub did not take an issue
+	startUnrecorded = "start_unrecorded" // an issue is filed, and the factory does not know its start
+	startRunning    = "start_running"    // another press is filing this plan
+	planFiled       = "plan_filed"
+)
+
+// handoffFiled is one issue of a plan that is filed already, by the App or by the developer's own gh.
+type handoffFiled struct {
+	Index int    `json:"index"`
+	Issue int    `json:"issue"`
+	URL   string `json:"url"`
+}
+
+// filedIssues are the issues of handoff id that are filed already, in the plan's order.
+func (s *Server) filedIssues(ctx context.Context, id, repository string) ([]handoffFiled, error) {
+	if s.HandoffStarts == nil {
+		return nil, nil
+	}
+	filed, err := s.HandoffStarts.FiledSlices(ctx, id)
+	if err != nil {
+		return nil, err
+	}
+	out := make([]handoffFiled, len(filed))
+	for i, f := range filed {
+		out[i] = handoffFiled{Index: f.Slice, Issue: f.Issue, URL: issueURL(repository, f.Issue)}
+	}
+	return out, nil
+}
+
+func issueURL(repository string, n int) string {
+	return fmt.Sprintf("https://github.com/%s/issues/%d", repository, n)
+}
+
+// issueRefs names issues as a sentence does: "#101", "#101 and #102", "#101, #102 and #103".
+func issueRefs(filed []handoffFiled) string {
+	refs := make([]string, len(filed))
+	for i, f := range filed {
+		refs[i] = fmt.Sprintf("#%d", f.Issue)
+	}
+	if len(refs) < 2 {
+		return strings.Join(refs, "")
+	}
+	last := len(refs) - 1
+	return strings.Join(refs[:last], ", ") + " and " + refs[last]
+}
+
+// filedCount says how much of a plan of all issues is filed.
+func filedCount(filed []handoffFiled, all int) string {
+	return fmt.Sprintf("%d of %d issues are filed: %s.", len(filed), all, issueRefs(filed))
+}
+
+// errPlanFiled refuses a change to plan, which has filed issues.
+func (s *Server) errPlanFiled(plan intake.Plan, filed []handoffFiled) error {
+	if all := len(slicesToFile(handoffDraft{WholePlans: s.wholePlans()}, plan)); len(filed) < all {
+		return toolError(planFiled + ": " + filedCount(filed, all) + " This plan can no longer change: start it to file the rest, or send a new one")
+	}
+	return toolError(planFiled + ": this plan is filed as " + issueRefs(filed) + " and can no longer change: send a new one")
+}
+
+// slicesToFile are the plan's issues that a start files: every one under wholePlans, else the first.
+// Each has its index.
+func slicesToFile(draft handoffDraft, plan intake.Plan) []intake.Issue {
+	n := min(1, len(plan.Issues))
+	if draft.WholePlans {
+		n = len(plan.Issues)
+	}
+	out := slices.Clone(plan.Issues[:n])
+	for i := range out {
+		if out[i].Index == 0 {
+			out[i].Index = i + 1
+		}
+	}
+	return out
+}
+
+// planStart is one press of Start on a checked plan: whose it is, what it files, and what is filed so
+// far, by an earlier press too.
+type planStart struct {
+	id     string // the handoff's
+	by     authn.Principal
+	login  string // by's, on GitHub
+	draft  handoffDraft
+	toFile []intake.Issue
+	filed  map[int]int // slice to issue
+}
+
+// already is slice's result when it was filed before this press.
+func (st *planStart) already(slice, issue int) handoffStartIssue {
+	return handoffStartIssue{Index: slice, Issue: issue, URL: issueURL(st.draft.Repository, issue), Labels: []string{}}
+}
+
+// failedText says what is filed once GitHub has stopped a start, and what the next one does.
+func (st *planStart) failedText() string {
+	var filed []handoffFiled
+	for _, is := range st.toFile {
+		if n := st.filed[is.Index]; n > 0 {
+			filed = append(filed, handoffFiled{Issue: n})
+		}
+	}
+	if len(filed) == 0 {
+		return "Could not file the issue on GitHub right now."
+	}
+	return filedCount(filed, len(st.toFile)) + " GitHub did not take the next one. Start again to file the rest."
+}
+
+// dependsOn are the filed issues that is waits for.
+func (st *planStart) dependsOn(is intake.Issue) []int32 {
+	var deps []int32
+	for _, dep := range is.DependsOn {
+		if n := st.filed[dep]; n > 0 && n <= math.MaxInt32 && !slices.Contains(deps, int32(n)) && len(deps) < 4 {
+			deps = append(deps, int32(n))
+		}
+	}
+	return deps
+}
+
+// startLabels are the labels is is filed with: factory/ready, last, starts the task.
+func startLabels(is intake.Issue) []string {
+	var labels []string
+	if is.Profile != "" {
+		labels = append(labels, "workflow:"+is.Profile)
+	}
+	if is.Outcome == intake.OutcomePlanFirst || is.Outcome == intake.OutcomeReport {
+		labels = append(labels, is.Outcome)
+	}
+	return append(labels, "factory/ready")
+}
+
+// fileSlice files one issue of the plan through the factory App, with its labels, and records it. A slice
+// that is filed already is answered as it is. One press at a time files a slice.
+func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal) {
+	if n := st.filed[is.Index]; n > 0 {
+		return st.already(is.Index, n), nil
+	}
+	now := s.handoffNow()
+	_, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, is.Index, now, now.Add(startLease))
+	if err != nil {
+		s.log().Error("handoff slice not claimed", "handoff", st.id, "slice", is.Index, "err", err)
+		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
+	}
+	if !ok { // another press holds the slice, or has filed it since this one read the plan
+		if filed, err := s.filedIssues(ctx, st.id, st.draft.Repository); err == nil {
+			for _, f := range filed {
+				if f.Index == is.Index {
+					return st.already(f.Index, f.Issue), nil
+				}
+			}
+		}
+		return handoffStartIssue{}, startRefused(http.StatusConflict, startRunning, "This plan is already being started. Open it again in a moment.")
+	}
+	labels := startLabels(is)
+	issue, err := s.IssueStarter.StartIssue(ctx, StartIssueRequest{
+		Repository: st.draft.Repository,
+		Title:      is.Title,
+		Body:       appendDependsOn(is.Body, st.dependsOn(is)),
+		Labels:     labels,
+		Viewer:     st.login,
+		Principal:  st.by.ID,
+	})
+	if err != nil {
+		s.log().Warn("handoff start failed", "handoff", st.id, "repository", st.draft.Repository, "err", err)
+		s.releaseSlice(ctx, st.id, is.Index)
+		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
+	}
+	// The App applied factory/ready, so the factory's intake starts the task only against this record:
+	// who the broker filed the issue for, never a marker in the issue (broker-confirmed handoff).
+	if err := s.HandoffStarts.RecordHandoffStart(ctx, store.HandoffStart{Repository: st.draft.Repository, Issue: issue.Number, Slice: is.Index,
+		Handoff: st.id, Principal: st.by.ID, Sub: st.by.Sub, Login: st.login, Labels: labels, StartedAt: now,
+		ExpiresAt: now.Add(store.HandoffStartTTL)}); err != nil {
+		s.log().Error("handoff start not recorded", "handoff", st.id, "repository", st.draft.Repository, "issue", issue.Number, "err", err)
+		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startUnrecorded, "The issue was filed at "+issue.URL+
+			", but its start could not be recorded: a maintainer can label it factory/ready.")
+	}
+	return handoffStartIssue{Index: is.Index, Issue: issue.Number, URL: issue.URL, Labels: labels,
+		Link: s.linkToProject(ctx, st.by, st.draft.Project, st.draft.Repository, issue.Number)}, nil
+}
+
+// releaseSlice ends a claim that filed nothing, even when the request itself is over. A claim it cannot
+// end lapses with startLease.
+func (s *Server) releaseSlice(ctx context.Context, id string, slice int) {
+	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWait)
+	defer cancel()
+	if err := s.HandoffStarts.ReleaseHandoffSlice(rctx, id, slice, s.handoffNow()); err != nil {
+		s.log().Warn("handoff slice not released", "handoff", id, "slice", slice, "err", err)
+	}
+}
````

- [ ] **Step 4: Call it, and refuse a change to a filed plan**

````diff
--- a/internal/humanapi/handoff.go
+++ b/internal/humanapi/handoff.go
@@ -10,7 +10,6 @@ import (
 	"errors"
 	"fmt"
 	"io"
-	"math"
 	"net/http"
 	"slices"
 	"strconv"
@@ -164,6 +163,7 @@ type handoffDraft struct {
 	DefaultChoice   *WorkflowChoice  `json:"defaultChoice,omitempty"`
 	ActiveChoice    *WorkflowChoice  `json:"activeChoice,omitempty"`
 	Project         *handoffProject  `json:"project,omitempty"`
+	Filed           []handoffFiled   `json:"filed,omitempty"`
 }
 
 type handoffChecked struct {
@@ -178,7 +178,9 @@ type handoffChecked struct {
 	WholePlans      bool             `json:"wholePlans,omitempty"`
 	Issues          []handoffIssue   `json:"issues,omitempty"`
 	Project         *handoffProject  `json:"project,omitempty"`
-	Tip             *adviceTip       `json:"tip,omitempty"`
+	// Filed are the plan's issues that are filed already: a start files only the others.
+	Filed []handoffFiled `json:"filed,omitempty"`
+	Tip   *adviceTip     `json:"tip,omitempty"`
 }
 
 // newHandoffChecked is the one checked view both handoff_check (MCP) and POST
@@ -199,6 +201,7 @@ func newHandoffChecked(checked planChecked, draft handoffDraft) handoffChecked {
 		WholePlans:      draft.WholePlans,
 		Issues:          draft.Issues,
 		Project:         draft.Project,
+		Filed:           draft.Filed,
 	}
 }
 
@@ -352,6 +355,13 @@ func (s *Server) handoffPlan(ctx context.Context, p authn.Principal, a handoffAr
 	if !storedArgs.Draft && s.Intake == nil {
 		return nil, toolError(noPlannerLine)
 	}
+	filed, err := s.filedIssues(ctx, row.ID, base.Repository)
+	if err != nil {
+		return nil, err
+	}
+	if len(filed) > 0 {
+		return nil, s.errPlanFiled(base, filed)
+	}
 	if a.Ceiling > 0 {
 		storedArgs.Ceiling = a.Ceiling
 	}
@@ -1263,6 +1273,10 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 	if !storedArgs.Draft && s.Intake == nil {
 		return planChecked{}, handoffDraft{}, toolError(noPlannerLine)
 	}
+	filed, err := s.filedIssues(ctx, row.ID, base.Repository)
+	if err != nil {
+		return planChecked{}, handoffDraft{}, err
+	}
 
 	var workflows []string
 	var workflowChoices []WorkflowChoice
@@ -1318,6 +1332,9 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 			want = ""
 		}
 		if base.Issues[0].Profile != want {
+			if len(filed) > 0 {
+				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
+			}
 			edited := clonePlanForEdit(base)
 			for i := range edited.Issues {
 				edited.Issues[i].Profile = want
@@ -1337,6 +1354,9 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 			return planChecked{}, handoffDraft{}, toolError("invalid_arguments: outcome is change, plan-first, review or report")
 		}
 		if intake.NormalizeOutcome(plan.Issues[0].Outcome) != want {
+			if len(filed) > 0 {
+				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
+			}
 			edited := clonePlanForEdit(plan)
 			for i := range edited.Issues {
 				edited.Issues[i].Outcome = want
@@ -1391,6 +1411,7 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 		DefaultChoice:   defaultChoice,
 		ActiveChoice:    activeChoice,
 		Project:         project,
+		Filed:           filed,
 	}
 	if len(plan.Issues) > 0 {
 		draft.Title = plan.Issues[0].Title
@@ -1436,9 +1457,13 @@ type IssueStarter interface {
 }
 
 // HandoffStartRecorder records a web start, so the factory can confirm the App's factory/ready on the
-// issue it filed (broker-confirmed handoff). *store.Store implements it.
+// issue it filed (broker-confirmed handoff), and keeps which slices of a plan are filed, so that a plan
+// is filed once however often it is started. *store.Store implements it.
 type HandoffStartRecorder interface {
 	RecordHandoffStart(ctx context.Context, h store.HandoffStart) error
+	FiledSlices(ctx context.Context, handoff string) ([]store.FiledSlice, error)
+	ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error)
+	ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error
 }
 
 type handoffCreateResponse struct {
@@ -1525,6 +1550,8 @@ func (s *Server) writeHandoffError(w http.ResponseWriter, err error) {
 		status := http.StatusBadRequest
 		if st := handoffProjectStatus(te); st != 0 {
 			status = st
+		} else if code == planFiled {
+			status = http.StatusConflict
 		}
 		writeHandoffRefusal(w, status, code, msg)
 		return
@@ -1806,83 +1833,28 @@ func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string,
 			return handoffStartResponse{}, startRefused(http.StatusForbidden, checked.CanStartWhy, "Starting tasks from here is not allowed.")
 		}
 	}
-	toFile := checked.Plan.Issues[:1]
-	if draft.WholePlans && len(checked.Plan.Issues) > 1 {
-		toFile = checked.Plan.Issues
-	}
-	type validatedIssue struct {
-		index int
-		title string
-		body  string
-		issue intake.Issue
-	}
-	validated := make([]validatedIssue, 0, len(toFile))
-	for i, is := range toFile {
+	st := &planStart{id: id, by: p, login: login, draft: draft, toFile: slicesToFile(draft, checked.Plan), filed: map[int]int{}}
+	for i, is := range st.toFile {
 		d, err := s.checkFinalDraft(ctx, is.Title, is.Body)
 		if err != nil {
 			return handoffStartResponse{}, &startRefusal{err: err}
 		}
-		idx := is.Index
-		if idx == 0 {
-			idx = i + 1
-		}
-		validated = append(validated, validatedIssue{index: idx, title: d.Title, body: d.Body, issue: is})
+		st.toFile[i].Title, st.toFile[i].Body = d.Title, d.Body
 	}
 	if s.IssueStarter == nil || s.HandoffStarts == nil {
 		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "Starting tasks from the web UI is not configured on this broker.")
 	}
-	now := s.handoffNow()
-	filedByIdx := make(map[int]int, len(validated))
-	results := make([]handoffStartIssue, 0, len(validated))
-	for _, v := range validated {
-		var deps []int32
-		for _, depIdx := range v.issue.DependsOn {
-			if num := filedByIdx[depIdx]; num > 0 && num <= math.MaxInt32 {
-				n32 := int32(num)
-				if !slices.Contains(deps, n32) && len(deps) < 4 {
-					deps = append(deps, n32)
-				}
-			}
+	for _, f := range draft.Filed {
+		st.filed[f.Index] = f.Issue
+	}
+	results := make([]handoffStartIssue, 0, len(st.toFile))
+	for _, is := range st.toFile {
+		res, no := s.fileSlice(ctx, st, is)
+		if no != nil {
+			return handoffStartResponse{}, no
 		}
-		body := appendDependsOn(v.body, deps)
-		var labels []string
-		if v.issue.Profile != "" {
-			labels = append(labels, "workflow:"+v.issue.Profile)
-		}
-		if v.issue.Outcome == intake.OutcomePlanFirst || v.issue.Outcome == intake.OutcomeReport {
-			labels = append(labels, v.issue.Outcome)
-		}
-		labels = append(labels, "factory/ready")
-		filed, err := s.IssueStarter.StartIssue(ctx, StartIssueRequest{
-			Repository: draft.Repository,
-			Title:      v.title,
-			Body:       body,
-			Labels:     labels,
-			Viewer:     login,
-			Principal:  p.ID,
-		})
-		if err != nil {
-			s.log().Warn("handoff start failed", "handoff", id, "repository", draft.Repository, "err", err)
-			return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_failed", "Could not file the issue on GitHub right now.")
-		}
-		// The App applied factory/ready, so the factory's intake starts the task only against this record:
-		// who the broker filed the issue for, never a marker in the issue (broker-confirmed handoff).
-		if err := s.HandoffStarts.RecordHandoffStart(ctx, store.HandoffStart{Repository: draft.Repository, Issue: filed.Number,
-			Handoff: id, Principal: p.ID, Sub: p.Sub, Login: login, Labels: labels, StartedAt: now,
-			ExpiresAt: now.Add(store.HandoffStartTTL)}); err != nil {
-			s.log().Error("handoff start not recorded", "handoff", id, "repository", draft.Repository, "issue", filed.Number, "err", err)
-			return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unrecorded", "The issue was filed at "+filed.URL+", but its start could not be recorded: a maintainer can label it factory/ready.")
-		}
-		if filed.Number > 0 {
-			filedByIdx[v.index] = filed.Number
-		}
-		results = append(results, handoffStartIssue{
-			Index:  v.index,
-			Issue:  filed.Number,
-			URL:    filed.URL,
-			Labels: labels,
-			Link:   s.linkToProject(ctx, p, draft.Project, draft.Repository, filed.Number),
-		})
+		st.filed[is.Index] = res.Issue
+		results = append(results, res)
 	}
 	resp := handoffStartResponse{
 		Repository: draft.Repository,
--- a/internal/humanapi/mcpstart.go
+++ b/internal/humanapi/mcpstart.go
@@ -43,6 +43,11 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	if !strings.EqualFold(draft.Repository, a.Repository) {
 		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository)
 	}
+	if len(draft.Filed) > 0 && len(draft.Filed) >= len(slicesToFile(draft, checked.Plan)) {
+		return s.startedResult(ctx, p, draft, filedResponse(draft), roomview.BlockIn{
+			Lines: []string{"This plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."},
+		}), nil
+	}
 	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
 	ans, answered := c.form(formConfirm)
 	if !answered {
@@ -66,12 +71,15 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	}
 	s.settleForm(key)
 	if start, _ := formBool(ans.Content["start"]); ans.Action != "accept" || !start {
-		why := "the developer did not confirm (" + formAction(ans.Action) + ")"
+		why, line := "the developer did not confirm ("+formAction(ans.Action)+")", "Nothing was filed. The plan is kept."
+		if len(draft.Filed) > 0 {
+			line = "Nothing more was filed. The plan is kept."
+		}
 		block := roomview.Block(roomview.BlockIn{
 			State:   roomview.BlockUnchanged,
 			Outcome: "not_started",
 			Title:   draft.Title,
-			Lines:   []string{"Nothing was filed. The plan is kept."},
+			Lines:   []string{line},
 		})
 		return blockResult{
 			state: roomview.BlockUnchanged,
@@ -100,6 +108,25 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	case no != nil:
 		return nil, toolError(no.code + ": " + no.message)
 	}
+	return s.startedResult(ctx, p, draft, resp, roomview.BlockIn{
+		Status:  "Planning",
+		Elapsed: time.Second,
+		Next:    "Maku plans, writes and reviews it. You are asked only if it needs you.",
+	}), nil
+}
+
+// filedResponse is a start's answer for a plan whose every issue is filed already.
+func filedResponse(draft handoffDraft) handoffStartResponse {
+	resp := handoffStartResponse{Repository: draft.Repository, Issue: draft.Filed[0].Issue, URL: draft.Filed[0].URL, Project: draft.Project}
+	for _, f := range draft.Filed {
+		resp.Issues = append(resp.Issues, handoffStartIssue{Index: f.Index, Issue: f.Issue, URL: f.URL, Labels: []string{}})
+	}
+	return resp
+}
+
+// startedResult is start's answer once the plan is filed: block says what is new, and the plan's first
+// issue heads it.
+func (s *Server) startedResult(ctx context.Context, p authn.Principal, draft handoffDraft, resp handoffStartResponse, block roomview.BlockIn) blockResult {
 	const followHint = "Follow this task with wait if your client can run it in the background; otherwise stop here."
 	out := map[string]any{
 		"state":      string(roomview.BlockStarted),
@@ -119,23 +146,21 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	if resp.Project != nil {
 		out["project"] = resp.Project
 	}
-	block := roomview.Block(roomview.BlockIn{
-		State:   roomview.BlockStarted,
-		Status:  "Planning",
-		Title:   draft.Title,
-		Issue:   resp.Issue,
-		Elapsed: time.Second,
-		Next:    "Maku plans, writes and reviews it. You are asked only if it needs you.",
-		PageURL: resp.URL,
-		Waiting: s.otherWaitingCount(ctx, p, ""),
-	})
-	return blockResult{state: roomview.BlockStarted, block: block, agent: followHint, data: out}, nil
+	block.State, block.Title, block.Issue, block.PageURL = roomview.BlockStarted, draft.Title, resp.Issue, resp.URL
+	block.Waiting = s.otherWaitingCount(ctx, p, "")
+	return blockResult{state: roomview.BlockStarted, block: roomview.Block(block), agent: followHint, data: out}
 }
+
 func (s *Server) startForm(ctx context.Context, p authn.Principal, checked planChecked, draft handoffDraft) (any, error) {
 	text, err := renderHandoffPlan(checked.Plan, s.handoffWorkflowName(ctx, p, "", checked.Plan), false, s.handoffNow())
 	if err != nil {
 		return nil, err
 	}
+	if len(draft.Filed) > 0 { // what is filed settles the workflow and the outcome: only the rest is asked about
+		question := filedCount(draft.Filed, len(slicesToFile(draft, checked.Plan))) + " File the rest on " + draft.Repository + "?\n\n" + text
+		rest := map[string]any{"start": map[string]any{"type": "boolean", "title": "File the rest", "default": false}}
+		return inputRequired{requests: map[string]any{formConfirm: formRequest(question, []string{"start"}, rest)}}, nil
+	}
 	props := map[string]any{"start": map[string]any{"type": "boolean", "title": "File and start", "default": false}, "plan_first": map[string]any{"type": "boolean", "title": "Plan first", "default": len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst}}
 	if len(draft.WorkflowChoices) > 1 {
 		names := make([]string, 0, len(draft.WorkflowChoices))
````

- [ ] **Step 5: See them pass, with the older start tests**

```bash
go test ./internal/humanapi -run 'Handoff|Start|WholePlan|Project|Filed|Agent' -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi
git commit -m "fix(broker): file each issue of a plan once"
```

## Task 3: A lost answer is looked for

GitHub can take an issue and its answer never arrive. The slice then has no number, and the next press would file it twice.

**Files:**
- Modify: `internal/github/app.go`, `internal/app/access.go`, `internal/humanapi/handofffiled.go`, `internal/humanapi/handoff.go`
- Test: `internal/github/app_test.go`, `internal/humanapi/handofffiled_test.go`, `internal/humanapi/handoff_test.go`

**Interfaces:**
- Consumes: task 1's `ClaimHandoffSlice` (its `since`) and `RecordHandoffSlice`; task 2's `planStart` and `fileSlice`
- Produces:
  - `(a *App) FindIssue(ctx context.Context, owner, repo, title string, since time.Time) (CreatedIssue, bool, error)`: the newest issue titled `title` that this App filed since `since`
  - `CreatedIssue.CreatedAt time.Time`, `StartIssueResult.CreatedAt time.Time`
  - `IssueStarter` gains `FindIssue(ctx context.Context, repository, title string, since time.Time) (issue StartIssueResult, ok bool, err error)`
  - `(s *Server) takeIssue(ctx context.Context, st *planStart, is intake.Issue, labels []string, since time.Time) (issue StartIssueResult, late bool, err error)`

- [ ] **Step 1: Write the failing test of the search**

````diff
--- a/internal/github/app_test.go
+++ b/internal/github/app_test.go
@@ -75,6 +75,9 @@ type fakeGitHub struct {
 	files map[string]bool
 	// contents are the JSON bodies a GET on /repos/<owner>/<name>/contents/<path> returns.
 	contents map[string]string
+	// issues is the JSON list a GET on cloud-native-ref's issues answers, and issuesQuery what was asked.
+	issues      string
+	issuesQuery url.Values
 	// hold, when set, runs before a request takes the fake's lock; false means it
 	// answered the request itself.
 	hold func(w http.ResponseWriter, r *http.Request) bool
@@ -178,6 +181,18 @@ func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 		f.comments = append(f.comments, c)
 		w.WriteHeader(http.StatusCreated)
 		_ = json.NewEncoder(w).Encode(c)
+	case r.URL.Path == "/repos/Smana/cloud-native-ref/issues" && strings.HasPrefix(auth, "ghs_installation-"):
+		switch {
+		case auth == f.stale || f.refuse:
+			f.refused++
+			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
+		case r.Method == http.MethodGet:
+			f.issuesQuery = r.URL.Query()
+			_, _ = w.Write([]byte(f.issues))
+		default:
+			w.WriteHeader(http.StatusCreated)
+			_, _ = w.Write([]byte(`{"number":41,"html_url":"https://github.com/Smana/cloud-native-ref/issues/41","created_at":"2026-12-31T12:00:05Z"}`))
+		}
 	case r.Method == http.MethodGet && r.URL.Path == "/user/583231" && strings.HasPrefix(auth, "ghs_installation-"):
 		_, _ = w.Write([]byte(`{"login":"octocat","id":583231}`))
 	case r.URL.Path == "/user/999" && strings.HasPrefix(auth, "ghs_installation-"):
@@ -1209,3 +1224,67 @@ func TestListDirAndReadFile(t *testing.T) {
 		t.Fatal("ReadFile accepted traversal path")
 	}
 }
+
+// The App finds the issue it filed when the reply to its creation was lost: its own, by title, since the
+// first try, and never a pull request or somebody else's issue.
+func TestFindIssueIsTheAppsOwn(t *testing.T) {
+	since := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
+	issue := func(n int, title, login, created, more string) string {
+		return fmt.Sprintf(`{"number":%d,"html_url":"https://github.com/Smana/cloud-native-ref/issues/%d","title":%q,"user":{"login":%q},"created_at":%q%s}`,
+			n, n, title, login, created, more)
+	}
+	const during, before = "2026-12-31T12:00:05Z", "2026-12-31T11:00:00Z"
+	for _, tc := range []struct {
+		name   string
+		issues []string
+		want   int // 0: none
+	}{
+		{"filed after all", []string{issue(9, "Another", bot, during, ""), issue(8, "Add retry", bot, during, "")}, 8},
+		{"GitHub's clock behind ours", []string{issue(8, "Add retry", bot, "2026-12-31T11:59:45Z", "")}, 8},
+		{"never filed", []string{issue(9, "Another", bot, during, "")}, 0},
+		{"an older one of the same title", []string{issue(3, "Add retry", bot, before, "")}, 0},
+		{"somebody else's", []string{issue(8, "Add retry", "octocat", during, "")}, 0},
+		{"a pull request", []string{issue(8, "Add retry", bot, during, `,"pull_request":{"url":"x"}`)}, 0},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			a, f, _ := app(t)
+			f.locked(func() { f.issues = "[" + strings.Join(tc.issues, ",") + "]" })
+			got, ok, err := a.FindIssue(t.Context(), "Smana", "cloud-native-ref", "Add retry ", since)
+			if err != nil || ok != (tc.want > 0) || got.Number != tc.want {
+				t.Fatalf("FindIssue = %+v %v %v, want #%d", got, ok, err, tc.want)
+			}
+			f.locked(func() {
+				q := f.issuesQuery
+				if q.Get("creator") != bot || q.Get("state") != "all" || q.Get("since") != "2026-12-31T11:59:30Z" || q.Get("sort") != "created" || q.Get("direction") != "desc" {
+					t.Errorf("asked for %v", q)
+				}
+				if perms := f.permsOf[f.current]; perms["issues"] != "write" || len(perms) != 1 {
+					t.Errorf("the token's permissions = %v, want issues alone", perms)
+				}
+			})
+		})
+	}
+}
+
+// A token GitHub no longer takes is minted again once, for the search and for the filing.
+func TestIssueCallsRetryA401Once(t *testing.T) {
+	a, f, _ := app(t)
+	f.locked(func() { f.issues = "[]" })
+	if _, _, err := a.FindIssue(t.Context(), "Smana", "cloud-native-ref", "x", time.Now()); err != nil {
+		t.Fatal(err)
+	}
+	f.locked(func() { f.stale = f.current })
+	got, err := a.CreateIssue(t.Context(), "Smana", "cloud-native-ref", "Add retry", "body", []string{"factory/ready"})
+	if err != nil || got.Number != 41 || got.HTMLURL == "" || got.CreatedAt.IsZero() {
+		t.Fatalf("CreateIssue = %+v, %v", got, err)
+	}
+	f.locked(func() {
+		if f.refused != 1 || f.tokens != 2 {
+			t.Errorf("refused %d, minted %d, want 1 and 2", f.refused, f.tokens)
+		}
+		f.refuse = true
+	})
+	if _, _, err := a.FindIssue(t.Context(), "Smana", "cloud-native-ref", "x", time.Now()); err == nil {
+		t.Fatal("a token refused twice found nothing, and said so without an error")
+	}
+}
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/github -run 'TestFindIssue|TestIssueCalls' -count=1
```

Expected: the build fails with `a.FindIssue undefined (type *App has no field or method FindIssue)`.

- [ ] **Step 3: Write the search**

Filing and finding share the retry with a fresh token, so `withIssueToken` holds it once.

````diff
--- a/internal/github/app.go
+++ b/internal/github/app.go
@@ -296,6 +296,34 @@ func (a *App) do(ctx context.Context, api *url.URL, method, path, query, bearer
 	return nil
 }
 
+// appSlug is the App's slug, read once: the bot login `<slug>[bot]` marks what the App wrote.
+func (a *App) appSlug(ctx context.Context, api *url.URL) (string, error) {
+	a.mu.Lock()
+	slug := a.slug
+	a.mu.Unlock()
+	if slug != "" {
+		return slug, nil
+	}
+	appJWT, err := a.appJWT()
+	if err != nil {
+		return "", err
+	}
+	// Two callers may both read it: the slug is the same.
+	var app struct {
+		Slug string `json:"slug"`
+	}
+	if err := a.do(ctx, api, http.MethodGet, "app", "", appJWT, nil, &app, maxReply); err != nil {
+		return "", err
+	}
+	if app.Slug == "" {
+		return "", errors.New("github: the App has no slug")
+	}
+	a.mu.Lock()
+	a.slug = app.Slug
+	a.mu.Unlock()
+	return app.Slug, nil
+}
+
 // installation returns a token for one repository, scoped down to commenting,
 // cached until refreshBefore its expiry, and the App's slug: the bot login
 // `<slug>[bot]` marks the App's own comments.
@@ -318,21 +346,8 @@ func (a *App) installation(ctx context.Context, api *url.URL, owner, repo string
 	if err != nil {
 		return "", "", err
 	}
-	if slug == "" {
-		// Two repositories' first mints may both read it: the slug is the same.
-		var app struct {
-			Slug string `json:"slug"`
-		}
-		if err := a.do(ctx, api, http.MethodGet, "app", "", appJWT, nil, &app, maxReply); err != nil {
-			return "", "", err
-		}
-		if app.Slug == "" {
-			return "", "", errors.New("github: the App has no slug")
-		}
-		slug = app.Slug
-		a.mu.Lock()
-		a.slug = slug
-		a.mu.Unlock()
+	if slug, err = a.appSlug(ctx, api); err != nil {
+		return "", "", err
 	}
 	var inst struct {
 		ID int64 `json:"id"`
@@ -844,10 +859,11 @@ func (a *App) issueInstallation(ctx context.Context, api *url.URL, owner, repo s
 	return out.Token, nil
 }
 
-// CreatedIssue is the issue CreateIssue opened on GitHub.
+// CreatedIssue is an issue the App opened on GitHub.
 type CreatedIssue struct {
-	Number  int    `json:"number"`
-	HTMLURL string `json:"html_url"`
+	Number    int       `json:"number"`
+	HTMLURL   string    `json:"html_url"`
+	CreatedAt time.Time `json:"created_at"`
 }
 
 // CreateIssue opens an issue on owner/repo with labels and returns its number and URL.
@@ -862,31 +878,83 @@ func (a *App) CreateIssue(ctx context.Context, owner, repo, title, body string,
 	if err != nil {
 		return CreatedIssue{}, err
 	}
-	call := func() (CreatedIssue, error) {
-		tok, err := a.issueInstallation(ctx, api, owner, repo)
-		if err != nil {
-			return CreatedIssue{}, err
-		}
-		payload := map[string]any{"title": title, "body": body}
-		if len(labels) > 0 {
-			payload["labels"] = labels
-		}
-		var out CreatedIssue
-		if err := a.do(ctx, api, http.MethodPost, "repos/"+owner+"/"+repo+"/issues", "", tok, payload, &out, maxReply); err != nil {
-			return CreatedIssue{}, err
-		}
-		if out.Number <= 0 || out.HTMLURL == "" {
-			return CreatedIssue{}, errors.New("github: the issue reply has no number or url")
-		}
-		return out, nil
+	payload := map[string]any{"title": title, "body": body}
+	if len(labels) > 0 {
+		payload["labels"] = labels
 	}
-	out, err := call()
+	var out CreatedIssue
+	err = a.withIssueToken(ctx, api, owner, repo, func(tok string) error {
+		return a.do(ctx, api, http.MethodPost, "repos/"+owner+"/"+repo+"/issues", "", tok, payload, &out, maxReply)
+	})
+	if err == nil && (out.Number <= 0 || out.HTMLURL == "") {
+		err = errors.New("github: the issue reply has no number or url")
+	}
+	if err != nil {
+		return CreatedIssue{}, err
+	}
+	return out, nil
+}
+
+// withIssueToken is one call with owner/repo's issues token, minted again once when GitHub refuses it.
+func (a *App) withIssueToken(ctx context.Context, api *url.URL, owner, repo string, call func(tok string) error) error {
+	tok, err := a.issueInstallation(ctx, api, owner, repo)
+	if err != nil {
+		return err
+	}
+	err = call(tok)
 	var ae *APIError
-	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
-		a.evictIssue(owner + "/" + repo)
-		out, err = call()
+	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
+		return err
 	}
-	return out, err
+	a.evictIssue(owner + "/" + repo)
+	if tok, err = a.issueInstallation(ctx, api, owner, repo); err != nil {
+		return err
+	}
+	return call(tok)
+}
+
+// clockSkew is how far GitHub's clock may run behind this one, when a time of ours is compared with an
+// issue's created_at.
+const clockSkew = 30 * time.Second
+
+// FindIssue is the newest issue titled title that the App itself opened on owner/repo since since; ok is
+// false when there is none. It answers whether an issue whose creation got no reply was filed after all.
+// It reads the App's newest perPage issues and pull requests, no more.
+func (a *App) FindIssue(ctx context.Context, owner, repo, title string, since time.Time) (issue CreatedIssue, ok bool, err error) {
+	if !validRepo(owner, repo) {
+		return CreatedIssue{}, false, ErrNotAPullRequest
+	}
+	api, err := a.api()
+	if err != nil {
+		return CreatedIssue{}, false, err
+	}
+	slug, err := a.appSlug(ctx, api)
+	if err != nil {
+		return CreatedIssue{}, false, err
+	}
+	title, since = strings.TrimSpace(title), since.Add(-clockSkew).UTC()
+	query := url.Values{"creator": {slug + "[bot]"}, "state": {"all"}, "sort": {"created"}, "direction": {"desc"},
+		"since": {since.Format(time.RFC3339)}, "per_page": {strconv.Itoa(perPage)}}.Encode()
+	var found []struct {
+		CreatedIssue
+		Title string `json:"title"`
+		User  struct {
+			Login string `json:"login"`
+		} `json:"user"`
+		PullRequest json.RawMessage `json:"pull_request"`
+	}
+	if err := a.withIssueToken(ctx, api, owner, repo, func(tok string) error {
+		return a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/issues", query, tok, nil, &found, maxPage)
+	}); err != nil {
+		return CreatedIssue{}, false, err
+	}
+	for _, f := range found {
+		if strings.TrimSpace(f.Title) == title && f.User.Login == slug+"[bot]" && f.PullRequest == nil && !f.CreatedAt.Before(since) &&
+			f.Number > 0 && f.HTMLURL != "" {
+			return f.CreatedIssue, true, nil
+		}
+	}
+	return CreatedIssue{}, false, nil
 }
 
 // comment is one attempt: a token, the search for the marker, then the post.
````

- [ ] **Step 4: See it pass**

```bash
go test ./internal/github -run 'Issue' -count=1
```

- [ ] **Step 5: Write the failing tests of the start**

````diff
--- a/internal/humanapi/handoff_test.go
+++ b/internal/humanapi/handoff_test.go
@@ -538,6 +538,18 @@ func (f *fakeHandoffStarts) ClaimHandoffSlice(_ context.Context, handoff string,
 	return s.tried, true, nil
 }
 
+func (f *fakeHandoffStarts) RecordHandoffSlice(_ context.Context, handoff string, n, issue int, now time.Time) error {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	if f.slice(handoff, n) == nil {
+		f.slices[handoff][n] = &fakeSlice{tried: now, until: now}
+	}
+	if s := f.slices[handoff][n]; s.issue == 0 {
+		s.issue = issue
+	}
+	return nil
+}
+
 func (f *fakeHandoffStarts) ReleaseHandoffSlice(_ context.Context, handoff string, n int, now time.Time) error {
 	f.mu.Lock()
 	defer f.mu.Unlock()
@@ -560,6 +572,10 @@ func (f *fakeHandoffStarts) RecordHandoffStart(_ context.Context, h store.Handof
 	return nil
 }
 
+func (f *fakeIssueStarter) FindIssue(context.Context, string, string, time.Time) (StartIssueResult, bool, error) {
+	return StartIssueResult{}, false, nil
+}
+
 func (f *fakeIssueStarter) StartIssue(_ context.Context, req StartIssueRequest) (StartIssueResult, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
--- a/internal/humanapi/handofffiled_test.go
+++ b/internal/humanapi/handofffiled_test.go
@@ -11,16 +11,31 @@ import (
 	"slices"
 	"strings"
 	"testing"
+	"time"
 
 	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/store"
 )
 
 // appGitHub is GitHub as the App files on it, from #101: it runs wait, then takes the issue unless down
-// says it does not.
+// says it does not. It takes the issue titled silent and never answers, once.
 type appGitHub struct {
 	fakeIssueStarter
-	wait func(title string)
-	down func(title string) bool
+	wait   func(title string)
+	down   func(title string) bool
+	silent string
+	took   time.Time // when it took its issues
+	looked []string  // the titles looked for
+}
+
+func (g *appGitHub) FindIssue(_ context.Context, repository, title string, _ time.Time) (StartIssueResult, bool, error) {
+	g.looked = append(g.looked, title)
+	for i, r := range slices.Backward(g.reqs) {
+		if r.Title == title {
+			return StartIssueResult{Number: 101 + i, URL: issueURL(repository, 101+i), CreatedAt: g.took}, true, nil
+		}
+	}
+	return StartIssueResult{}, false, nil
 }
 
 func (g *appGitHub) StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error) {
@@ -30,7 +45,12 @@ func (g *appGitHub) StartIssue(ctx context.Context, req StartIssueRequest) (Star
 	if g.down != nil && g.down(req.Title) {
 		return StartIssueResult{}, errors.New("github is down")
 	}
-	return g.fakeIssueStarter.StartIssue(ctx, req)
+	res, err := g.fakeIssueStarter.StartIssue(ctx, req)
+	if err == nil && req.Title == g.silent {
+		g.silent = ""
+		return StartIssueResult{}, errors.New("no answer from github")
+	}
+	return res, err
 }
 
 // titles are the issues GitHub took, in order.
@@ -146,6 +166,64 @@ func TestAPlanIsFiledOnceHoweverOftenItIsStarted(t *testing.T) {
 	}
 }
 
+// GitHub took an issue and its answer was lost: the next press finds it instead of filing it again.
+func TestAStartFindsTheIssueWhoseAnswerWasLost(t *testing.T) {
+	const late = "The issue was filed at https://github.com/smana/ai-native-ref/issues/%s by an earlier start, and the factory no longer starts it by itself: a maintainer can label it factory/ready."
+	for _, tc := range []struct {
+		name    string
+		lost    string
+		age     time.Duration // the lost issue's, at the second press
+		refusal string        // the second press's; a third one goes on
+		started bool          // whether the factory gets a start record for the lost issue
+	}{
+		{name: "soon enough for the factory to start it", lost: "intake: slice 2", age: time.Minute, started: true},
+		{name: "after the factory has refused its label", lost: "intake: slice 2", age: 10 * time.Minute,
+			refusal: strings.Replace(late, "%s", "102", 1) + " Start again to file the rest."},
+		{name: "the last one, after the factory has refused its label", lost: "intake: slice 3", age: 10 * time.Minute,
+			refusal: strings.Replace(late, "%s", "103", 1)},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			r := newPlanRig(t, threeSlices...)
+			r.github.silent, r.github.took = tc.lost, r.srv.handoffNow().Add(-tc.age)
+			if _, no := r.start(t, http.StatusServiceUnavailable); no.Error != "start_failed" {
+				t.Fatalf("the first press says %+v", no)
+			}
+			if tc.refusal != "" {
+				if _, no := r.start(t, http.StatusServiceUnavailable); no.Error != "start_unrecorded" || no.Message != tc.refusal {
+					t.Fatalf("the second press says %+v, want %q", no, tc.refusal)
+				}
+			}
+			if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102, 103}) {
+				t.Fatalf("the plan is filed as %v", got)
+			}
+			if got := r.github.titles(); !slices.Equal(got, threeSlices) {
+				t.Fatalf("filed in all: %q", got)
+			}
+			if !slices.Equal(r.github.looked, []string{tc.lost}) {
+				t.Fatalf("looked for %q: only a slice tried before is looked for", r.github.looked)
+			}
+			lost := 101 + slices.Index(threeSlices, tc.lost)
+			if got := slices.ContainsFunc(r.starts.recs, func(h store.HandoffStart) bool { return h.Issue == lost }); got != tc.started {
+				t.Fatalf("a start record for the lost issue = %v, want %v", got, tc.started)
+			}
+			if body := r.github.reqs[2].Body; !strings.Contains(body, "<!-- maku depends-on: #102 -->") {
+				t.Fatalf("the last slice does not wait for the second:\n%s", body)
+			}
+		})
+	}
+}
+
+// Two slices of one title: the first one's issue is never taken for the second's.
+func TestAStartTellsTwoSlicesOfOneTitleApart(t *testing.T) {
+	r := newPlanRig(t, "docs: fix a link", "docs: fix a link")
+	calls := 0
+	r.github.down = func(string) bool { calls++; return calls == 2 }
+	r.start(t, http.StatusServiceUnavailable)
+	if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102}) {
+		t.Fatalf("the plan is filed as %v, want two issues", got)
+	}
+}
+
 func TestTwoStartsAtOnceFileOnePlan(t *testing.T) {
 	r := newPlanRig(t, threeSlices...)
 	filing, goOn := make(chan struct{}), make(chan struct{})
````

- [ ] **Step 6: See them fail**

```bash
go test ./internal/humanapi -run 'TestAStartFindsTheIssue|TestAStartTells' -count=1
```

Expected: the build fails with `unknown field CreatedAt in struct literal of type StartIssueResult`.

- [ ] **Step 7: Look before filing a slice again**

````diff
--- a/internal/app/access.go
+++ b/internal/app/access.go
@@ -118,7 +118,16 @@ func (g githubIssueStarter) StartIssue(ctx context.Context, req humanapi.StartIs
 	if err != nil {
 		return humanapi.StartIssueResult{}, err
 	}
-	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL}, nil
+	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL, CreatedAt: iss.CreatedAt}, nil
+}
+
+func (g githubIssueStarter) FindIssue(ctx context.Context, repository, title string, since time.Time) (humanapi.StartIssueResult, bool, error) {
+	owner, repo, ok := strings.Cut(repository, "/")
+	if !ok {
+		return humanapi.StartIssueResult{}, false, fmt.Errorf("invalid repository %q", repository)
+	}
+	iss, found, err := g.app.FindIssue(ctx, owner, repo, title, since)
+	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL, CreatedAt: iss.CreatedAt}, found, err
 }
 
 // accessTTL is the window a GitHub answer is trusted: human.access's TTL, which config.Load defaults
--- a/internal/humanapi/handoff.go
+++ b/internal/humanapi/handoff.go
@@ -1445,15 +1445,19 @@ type StartIssueRequest struct {
 	Principal  string
 }
 
-// StartIssueResult is the filed GitHub issue's number and URL.
+// StartIssueResult is the filed GitHub issue's number and URL, and when GitHub took it.
 type StartIssueResult struct {
-	Number int    `json:"issue"`
-	URL    string `json:"url"`
+	Number    int       `json:"issue"`
+	URL       string    `json:"url"`
+	CreatedAt time.Time `json:"-"`
 }
 
-// IssueStarter files a handoff's issue on GitHub and applies its labels for a linked viewer.
+// IssueStarter files a handoff's issue on GitHub and applies its labels for a linked viewer. FindIssue is
+// the newest issue titled title that it filed on repository since since: GitHub can take an issue, and its
+// answer never arrive.
 type IssueStarter interface {
 	StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error)
+	FindIssue(ctx context.Context, repository, title string, since time.Time) (issue StartIssueResult, ok bool, err error)
 }
 
 // HandoffStartRecorder records a web start, so the factory can confirm the App's factory/ready on the
@@ -1464,6 +1468,7 @@ type HandoffStartRecorder interface {
 	FiledSlices(ctx context.Context, handoff string) ([]store.FiledSlice, error)
 	ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error)
 	ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error
+	RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error
 }
 
 type handoffCreateResponse struct {
--- a/internal/humanapi/handofffiled.go
+++ b/internal/humanapi/handofffiled.go
@@ -5,6 +5,7 @@ package humanapi
 import (
 	"context"
 	"fmt"
+	"maps"
 	"math"
 	"net/http"
 	"slices"
@@ -23,6 +24,10 @@ const startLease = mcpTimeout + 5*time.Second
 // releaseWait bounds the write that ends a claim.
 const releaseWait = 3 * time.Second
 
+// recordGrace is how long the factory waits for the start record of an issue the App labelled
+// (intake's handoffGrace). A record that comes later starts nothing: the label is refused by then.
+const recordGrace = 2 * time.Minute
+
 // The reasons a start stops for, and a change to a plan that has filed issues.
 const (
 	startFailed     = "start_failed"     // GitHub did not take an issue
@@ -153,6 +158,30 @@ func startLabels(is intake.Issue) []string {
 	return append(labels, "factory/ready")
 }
 
+// takeIssue files is on GitHub with labels. A slice that was tried since since may be filed all the same: its
+// issue is looked for first, and late says that the factory no longer waits for the start of the one found.
+func (s *Server) takeIssue(ctx context.Context, st *planStart, is intake.Issue, labels []string, since time.Time) (issue StartIssueResult, late bool, err error) {
+	if !since.IsZero() {
+		found, ok, err := s.IssueStarter.FindIssue(ctx, st.draft.Repository, is.Title, since)
+		if err != nil {
+			return StartIssueResult{}, false, err
+		}
+		// Two slices may have one title: the issue of another slice is not this one's.
+		if ok && !slices.Contains(slices.Collect(maps.Values(st.filed)), found.Number) {
+			return found, s.handoffNow().Sub(found.CreatedAt) >= recordGrace, nil
+		}
+	}
+	issue, err = s.IssueStarter.StartIssue(ctx, StartIssueRequest{
+		Repository: st.draft.Repository,
+		Title:      is.Title,
+		Body:       appendDependsOn(is.Body, st.dependsOn(is)),
+		Labels:     labels,
+		Viewer:     st.login,
+		Principal:  st.by.ID,
+	})
+	return issue, false, err
+}
+
 // fileSlice files one issue of the plan through the factory App, with its labels, and records it. A slice
 // that is filed already is answered as it is. One press at a time files a slice.
 func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal) {
@@ -160,7 +189,7 @@ func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue)
 		return st.already(is.Index, n), nil
 	}
 	now := s.handoffNow()
-	_, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, is.Index, now, now.Add(startLease))
+	since, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, is.Index, now, now.Add(startLease))
 	if err != nil {
 		s.log().Error("handoff slice not claimed", "handoff", st.id, "slice", is.Index, "err", err)
 		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
@@ -176,27 +205,32 @@ func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue)
 		return handoffStartIssue{}, startRefused(http.StatusConflict, startRunning, "This plan is already being started. Open it again in a moment.")
 	}
 	labels := startLabels(is)
-	issue, err := s.IssueStarter.StartIssue(ctx, StartIssueRequest{
-		Repository: st.draft.Repository,
-		Title:      is.Title,
-		Body:       appendDependsOn(is.Body, st.dependsOn(is)),
-		Labels:     labels,
-		Viewer:     st.login,
-		Principal:  st.by.ID,
-	})
+	issue, late, err := s.takeIssue(ctx, st, is, labels, since)
 	if err != nil {
 		s.log().Warn("handoff start failed", "handoff", st.id, "repository", st.draft.Repository, "err", err)
 		s.releaseSlice(ctx, st.id, is.Index)
 		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
 	}
+	if late {
+		if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, is.Index, issue.Number, now); err != nil {
+			s.log().Error("handoff slice not recorded", "handoff", st.id, "slice", is.Index, "issue", issue.Number, "err", err)
+			s.releaseSlice(ctx, st.id, is.Index)
+		}
+		text := "The issue was filed at " + issue.URL + " by an earlier start, and the factory no longer starts it by itself: a maintainer can label it factory/ready."
+		if is.Index != st.toFile[len(st.toFile)-1].Index {
+			text += " Start again to file the rest."
+		}
+		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startUnrecorded, text)
+	}
 	// The App applied factory/ready, so the factory's intake starts the task only against this record:
 	// who the broker filed the issue for, never a marker in the issue (broker-confirmed handoff).
 	if err := s.HandoffStarts.RecordHandoffStart(ctx, store.HandoffStart{Repository: st.draft.Repository, Issue: issue.Number, Slice: is.Index,
 		Handoff: st.id, Principal: st.by.ID, Sub: st.by.Sub, Login: st.login, Labels: labels, StartedAt: now,
 		ExpiresAt: now.Add(store.HandoffStartTTL)}); err != nil {
 		s.log().Error("handoff start not recorded", "handoff", st.id, "repository", st.draft.Repository, "issue", issue.Number, "err", err)
+		s.releaseSlice(ctx, st.id, is.Index)
 		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startUnrecorded, "The issue was filed at "+issue.URL+
-			", but its start could not be recorded: a maintainer can label it factory/ready.")
+			", but its start could not be recorded. Start again: it is not filed twice.")
 	}
 	return handoffStartIssue{Index: is.Index, Issue: issue.Number, URL: issue.URL, Labels: labels,
 		Link: s.linkToProject(ctx, st.by, st.draft.Project, st.draft.Repository, issue.Number)}, nil
````

- [ ] **Step 8: See them pass**

```bash
go test ./internal/humanapi -run 'Handoff|Start|WholePlan|Project|Filed|Agent' -count=1
go vet ./internal/app
```

- [ ] **Step 9: Commit**

```bash
git add internal/github internal/humanapi internal/app/access.go
git commit -m "fix(broker): find an issue GitHub took without answering"
```

## Task 4: The terminal files a plan once

`maku start` files with the developer's own `gh`, so the broker cannot see it. It now asks what is filed, and tells the broker each new number.

**Files:**
- Modify: `internal/humanapi/handofffiled.go`, `internal/humanapi/server.go`, `internal/maku/client.go`, `internal/maku/issuefile.go`, `internal/app/maku.go`, `website/content/docs/reference/api.md`, `website/content/docs/reference/cli.md`
- Test: `internal/humanapi/handofffiled_test.go`, `internal/app/maku_start_again_test.go` (new), `internal/app/maku_test.go`, `internal/maku/gh_test.go`

**Interfaces:**
- Consumes: task 1's `RecordHandoffSlice`; task 2's `filedIssues`, `slicesToFile` and the check's `filed`
- Produces:
  - `POST /api/handoffs/{id}/filed` with `{"slice": 1, "issue": 42}`, which answers `{"filed": [{"index", "issue", "url"}]}`
  - `maku.Client.HandoffTold(ctx context.Context, id string, slice, issue int) error`
  - `maku.FileInOrder(ctx context.Context, repo string, issues []HandoffIssue, before []FiledIssue, file IssueFiler, told func(FiledIssue)) ([]FiledIssue, error)`
  - `maku.HandoffFiled(checked HandoffCheckResponse, issues []HandoffIssue) []FiledIssue`; `FiledIssue` gains `Before` and `Started`
  - `maku.GHIssueStarted(ctx context.Context, repo string, issue int) (bool, error)`: whether the issue has ever had `factory/ready`. `app.Maku.IssueStarted` stands in for it in a test

- [ ] **Step 1: Write the failing test of the route**

````diff
--- a/internal/humanapi/handofffiled_test.go
+++ b/internal/humanapi/handofffiled_test.go
@@ -336,3 +336,38 @@ func TestAnAgentIsAskedAboutTheRestOfAPlan(t *testing.T) {
 		t.Fatalf("GitHub has %q", got)
 	}
 }
+
+// The terminal files with the developer's own gh, and tells the broker: the page then files only the rest.
+func TestWhatTheTerminalFiledIsNotFiledAgain(t *testing.T) {
+	r := newPlanRig(t, threeSlices...)
+	told := answer[handoffCheckResponse](t, r.post(t, "dev", "/filed", `{"slice":1,"issue":42}`), http.StatusOK)
+	if want := []handoffFiled{{1, 42, "https://github.com/smana/ai-native-ref/issues/42"}}; !slices.Equal(told.Filed, want) {
+		t.Fatalf("filed = %+v, want %+v", told.Filed, want)
+	}
+	if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{42, 101, 102}) {
+		t.Fatalf("the plan is filed as %v", got)
+	}
+	if body := r.github.reqs[0].Body; !strings.Contains(body, "<!-- maku depends-on: #42 -->") {
+		t.Fatalf("slice 2 does not wait for the terminal's issue:\n%s", body)
+	}
+	// The factory trusts what the broker filed itself, never a number a caller names.
+	if slices.ContainsFunc(r.starts.recs, func(h store.HandoffStart) bool { return h.Issue == 42 }) {
+		t.Fatalf("a caller's number became a start record: %+v", r.starts.recs)
+	}
+	for _, tc := range []struct {
+		name, body, user string
+		status           int
+	}{
+		{"a slice the plan lacks", `{"slice":4,"issue":43}`, "dev", http.StatusBadRequest},
+		{"no slice", `{"issue":43}`, "dev", http.StatusBadRequest},
+		{"no issue", `{"slice":2,"issue":0}`, "dev", http.StatusBadRequest},
+		{"an unknown field", `{"slice":2,"issue":43,"url":"x"}`, "dev", http.StatusBadRequest},
+		{"somebody else's plan", `{"slice":2,"issue":43}`, "own", http.StatusNotFound},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			if rec := r.post(t, tc.user, "/filed", tc.body); rec.Code != tc.status {
+				t.Fatalf("answer = %d %s, want %d", rec.Code, rec.Body, tc.status)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/humanapi -run TestWhatTheTerminalFiled -count=1
```

Expected: `answer = 404 404 page not found`.

- [ ] **Step 3: Write the route**

````diff
--- a/internal/humanapi/handofffiled.go
+++ b/internal/humanapi/handofffiled.go
@@ -4,7 +4,9 @@ package humanapi
 
 import (
 	"context"
+	"errors"
 	"fmt"
+	"io"
 	"maps"
 	"math"
 	"net/http"
@@ -14,6 +16,7 @@ import (
 
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/intake"
+	"github.com/Smana/maku/internal/mcpwire"
 	"github.com/Smana/maku/internal/store"
 )
 
@@ -245,3 +248,56 @@ func (s *Server) releaseSlice(ctx context.Context, id string, slice int) {
 		s.log().Warn("handoff slice not released", "handoff", id, "slice", slice, "err", err)
 	}
 }
+
+const badFiledArgs = "invalid_arguments: filed takes {slice, issue}: a slice of the plan and the issue it was filed as"
+
+// handoffFiledRoute is POST /api/handoffs/{id}/filed: maku start names the issue that the developer's own
+// gh filed for a slice of their plan, so that a later start, from anywhere, files only the rest. It is
+// their word about their own plan: it starts nothing, and the factory never reads it.
+func (s *Server) handoffFiledRoute(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.principal(w, r)
+	if !ok {
+		return
+	}
+	if !s.mcpAllow(p.ID) {
+		s.rejected(r.Context(), rejectRateLimited)
+		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
+		return
+	}
+	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
+	var in struct {
+		Slice int `json:"slice"`
+		Issue int `json:"issue"`
+	}
+	id := strings.TrimSpace(r.PathValue("id"))
+	if err != nil || mcpwire.DecodeArgs(raw, &in) != nil || in.Issue <= 0 || in.Issue > math.MaxInt32 || id == "" || len(id) > 128 {
+		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", badFiledArgs)
+		return
+	}
+	ctx, cancel := mcpContext(r)
+	defer cancel()
+	filed, err := s.recordFiled(ctx, p, id, in.Slice, in.Issue)
+	if err != nil {
+		s.writeHandoffError(w, err)
+		return
+	}
+	writeJSON(w, map[string]any{"filed": filed})
+}
+
+// recordFiled records issue as slice of p's handoff id, and answers what is filed of it.
+func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string, slice, issue int) ([]handoffFiled, error) {
+	if s.Handoffs == nil || s.HandoffStarts == nil {
+		return nil, errors.New("humanapi: no handoff store wired")
+	}
+	_, _, plan, err := s.readHandoff(ctx, p, id, "", false, intake.SurfaceSession)
+	if err != nil {
+		return nil, err
+	}
+	if !slices.ContainsFunc(slicesToFile(handoffDraft{WholePlans: true}, plan), func(is intake.Issue) bool { return is.Index == slice }) {
+		return nil, toolError(badFiledArgs)
+	}
+	if err := s.HandoffStarts.RecordHandoffSlice(ctx, id, slice, issue, s.handoffNow()); err != nil {
+		return nil, err
+	}
+	return s.filedIssues(ctx, id, plan.Repository)
+}
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -459,6 +459,7 @@ func (s *Server) Routes() http.Handler {
 	mux.HandleFunc("GET /api/handoffs/repositories", s.handoffRepositoriesRoute)
 	mux.HandleFunc("POST /api/handoffs/{id}/check", s.handoffCheckRoute)
 	mux.HandleFunc("POST /api/handoffs/{id}/start", s.handoffStartRoute)
+	mux.HandleFunc("POST /api/handoffs/{id}/filed", s.handoffFiledRoute)
 	mux.HandleFunc("POST /api/handoffs/{id}/links", s.handoffLinksRoute)
 	mux.HandleFunc("GET /api/rooms/{id}/summary", s.roomSummary)
 	mux.HandleFunc("GET /api/rooms/{id}/brief", s.roomBriefRoute)
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1368,6 +1368,25 @@ The broker asks the factory for each link with the caller's own token. The facto
 project again, and links only for a caller who can write the umbrella's repository and the
 issue's.
 
+### A plan is filed once {#filed-once}
+
+The broker keeps which issues of a handoff are filed, for as long as the handoff itself.
+`POST /api/handoffs/{id}/check` lists them as `filed: [{index, issue, url}]`, and
+`POST /api/handoffs/{id}/start` files only the others, whoever filed the first ones. Pressed again on a
+plan that is filed, it files nothing and answers with the same issues. A handoff with a filed issue no
+longer changes: an answer, another workflow or another outcome is refused.
+
+| Reason | HTTP on `/api/handoffs` | One line |
+|---|---|---|
+| `start_failed` | `503` | GitHub did not take an issue. The message names the issues that are filed; start again to file the rest |
+| `start_running` | `409` | another start is filing this plan now |
+| `start_unrecorded` | `503` | an issue is filed and the factory does not know its start. The message says what to do |
+| `plan_filed` | `409` | the plan has a filed issue: send a new one to change it |
+
+`POST /api/handoffs/{id}/filed` with `{"slice": n, "issue": n}` records the issue that the developer's own
+`gh` filed for one slice, and answers the `filed` list. `maku start` sends it after each issue. It starts
+nothing: the factory starts a task only from a maintainer's label, or from a start that the broker filed.
+
 ### Coordination on `/mcp`
 
 `coordination_plan` (v4 MR4) plans one change across two public repositories on the planner's own
````

- [ ] **Step 4: See it pass**

```bash
go test ./internal/humanapi -run 'Filed|Handoff' -count=1
```

- [ ] **Step 5: Write the failing tests of the command**

The factory takes `factory/ready` off an issue as soon as it has its task. So the label says nothing about a second start: GitHub's list of the issue's events does, and it keeps the label for good.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_start_again_test.go
@@ -0,0 +1,233 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"fmt"
+	"net/http"
+	"slices"
+	"strings"
+	"testing"
+)
+
+// startAgain is a broker that keeps which slices of plan h1 are filed, a developer's gh that files and
+// labels issues from #101, and what each of them saw.
+type startAgain struct {
+	slices  int            // the plan's
+	filed   map[int]int    // the broker's record: slice to issue
+	refuse  bool           // the broker cannot keep a record
+	labels  map[int]string // GitHub's: an issue's labels, joined
+	started map[int]bool   // GitHub's history: an issue that has had factory/ready
+	titles  []string       // what gh filed
+	bodies  []string
+	asked   []string
+	failAt  string // the title gh fails to file
+	noLabel int    // the issue gh fails to label factory/ready
+	noStart bool   // the developer may file, not start
+}
+
+func (s *startAgain) handoff(path string, raw []byte) (int, string) {
+	filed := []map[string]any{}
+	for i := 1; i <= s.slices; i++ {
+		if n := s.filed[i]; n > 0 {
+			filed = append(filed, map[string]any{"index": i, "issue": n, "url": fmt.Sprintf("https://github.com/acme/web/issues/%d", n)})
+		}
+	}
+	switch path {
+	case "/api/handoffs/h1/check":
+		issues := []map[string]any{}
+		for i := 1; i <= s.slices; i++ {
+			is := map[string]any{"index": i, "title": fmt.Sprintf("slice %d", i), "body": "## Goal", "profile": "standard"}
+			if i > 1 {
+				is["dependsOn"] = []int{i - 1}
+			}
+			issues = append(issues, is)
+		}
+		out, _ := json.Marshal(map[string]any{"id": "h1", "hash": "sha256:1", "canStart": !s.noStart, "canStartWhy": "not_enabled", "workflow": "standard",
+			"repository": "acme/web", "title": "slice 1", "body": "## Goal", "wholePlans": true, "filed": filed,
+			"plan": map[string]any{"repository": "acme/web", "issues": issues}})
+		return http.StatusOK, string(out)
+	case "/api/handoffs/h1/filed":
+		var in struct{ Slice, Issue int }
+		if s.refuse || json.Unmarshal(raw, &in) != nil {
+			return http.StatusServiceUnavailable, `{"error":"unavailable","message":"the database is down"}`
+		}
+		s.filed[in.Slice] = in.Issue
+		return http.StatusOK, `{"filed":[]}`
+	}
+	return http.StatusNotFound, `{"error":"not_found"}`
+}
+
+// run is `maku start --plan h1`, answering yes.
+func (s *startAgain) run(t *testing.T) (string, error) {
+	t.Helper()
+	b := newMakuBroker(t)
+	b.handoff = s.handoff
+	r, out := configured(t, b)
+	r.Ask = func(q string) (bool, error) { s.asked = append(s.asked, q); return true, nil }
+	r.FileIssue = func(_ context.Context, repo, title, body string) (string, error) {
+		if title == s.failAt {
+			return "", errors.New("gh issue create: connection reset")
+		}
+		s.titles, s.bodies = append(s.titles, title), append(s.bodies, body)
+		return fmt.Sprintf("https://github.com/%s/issues/%d", repo, 100+len(s.titles)), nil
+	}
+	r.AddLabel = func(_ context.Context, _ string, n int, label string) error {
+		s.labels[n] += label + " "
+		return nil
+	}
+	r.LabelIssue = func(_ context.Context, _ string, n int, label string) error {
+		if n == s.noLabel {
+			return errors.New("gh issue edit: connection reset")
+		}
+		s.labels[n] += label + " "
+		s.started[n] = true
+		return nil
+	}
+	r.IssueStarted = func(_ context.Context, _ string, n int) (bool, error) { return s.started[n], nil }
+	err := r.Run(t.Context(), []string{"start", "--plan", "h1"})
+	return out.String(), err
+}
+
+func newStartAgain(n int) *startAgain {
+	return &startAgain{slices: n, filed: map[int]int{}, labels: map[int]string{}, started: map[int]bool{}}
+}
+
+func (s *startAgain) want(t *testing.T, issues int) {
+	t.Helper()
+	var titles []string
+	for i := 1; i <= issues; i++ {
+		titles = append(titles, fmt.Sprintf("slice %d", i))
+		if got := s.labels[100+i]; got != "workflow:standard factory/ready " {
+			t.Errorf("#%d is labelled %q", 100+i, got)
+		}
+	}
+	if !slices.Equal(s.titles, titles) {
+		t.Errorf("gh filed %q, want %q", s.titles, titles)
+	}
+}
+
+func contains(t *testing.T, got string, wants ...string) {
+	t.Helper()
+	for _, want := range wants {
+		if !strings.Contains(got, want) {
+			t.Errorf("missing %q in:\n%s", want, got)
+		}
+	}
+}
+
+func TestTheSameStartCommandFilesOnlyTheRest(t *testing.T) {
+	s := newStartAgain(3)
+	s.failAt = "slice 3"
+	_, err := s.run(t)
+	if err == nil {
+		t.Fatal("a filing that failed is no error")
+	}
+	contains(t, err.Error(), "filed 2 of 3 issues", "connection reset", "maku start --plan h1")
+
+	s.failAt = ""
+	out, err := s.run(t)
+	if err != nil {
+		t.Fatalf("the second start: %v\n%s", err, out)
+	}
+	s.want(t, 3)
+	contains(t, out, "Filed already: https://github.com/acme/web/issues/101, https://github.com/acme/web/issues/102", "Filed https://github.com/acme/web/issues/103", "Started 3 issues")
+	contains(t, s.bodies[2], "<!-- maku depends-on: #102 -->")
+	if want := []string{"File and start? [y/N] ", "File the rest and start? [y/N] "}; !slices.Equal(s.asked, want) {
+		t.Fatalf("asked %q, want %q", s.asked, want)
+	}
+
+	// The factory takes factory/ready off an issue as soon as it has its task: started all the same.
+	for n := range s.labels {
+		s.labels[n] = "workflow:standard "
+	}
+	out, err = s.run(t)
+	if err != nil {
+		t.Fatal(err)
+	}
+	contains(t, out, "This plan is filed and started already.")
+	if len(s.titles) != 3 || s.labels[101] != "workflow:standard " {
+		t.Fatalf("started again: filed %q, #101 is labelled %q", s.titles, s.labels[101])
+	}
+	if len(s.asked) != 2 {
+		t.Fatalf("asked again about a plan with nothing left to do: %q", s.asked)
+	}
+}
+
+func TestTheSameStartCommandLabelsWhatWasLeftUnlabelled(t *testing.T) {
+	for _, n := range []int{1, 2} {
+		t.Run(fmt.Sprintf("%d issues", n), func(t *testing.T) {
+			s := newStartAgain(n)
+			s.noLabel = 100 + n
+			_, err := s.run(t)
+			if err == nil {
+				t.Fatal("a label that failed is no error")
+			}
+			contains(t, err.Error(), fmt.Sprintf("filed https://github.com/acme/web/issues/%d without factory/ready", 100+n), "maku start --plan h1")
+
+			s.noLabel = 0
+			s.labels[100+n] = "" // the first run's workflow label: put again below, as GitHub would keep one
+			out, err := s.run(t)
+			if err != nil {
+				t.Fatal(err)
+			}
+			s.want(t, n)
+			contains(t, out, "Started")
+			if last := s.asked[len(s.asked)-1]; last != "Start what is not started yet? [y/N] " {
+				t.Fatalf("asked %q", last)
+			}
+		})
+	}
+}
+
+// Someone who may not start tasks files the plan once too, and is asked nothing they cannot do.
+func TestAFiledPlanWaitsForSomeoneWhoMayStartIt(t *testing.T) {
+	s := newStartAgain(2)
+	s.noStart = true
+	if out, err := s.run(t); err != nil || !strings.Contains(out, "Not started: ") {
+		t.Fatalf("the first start: %v\n%s", err, out)
+	}
+	out, err := s.run(t)
+	if err != nil {
+		t.Fatal(err)
+	}
+	contains(t, out, "Not started: ")
+	if len(s.titles) != 2 || len(s.asked) != 1 {
+		t.Fatalf("filed %q, asked %q", s.titles, s.asked)
+	}
+}
+
+func TestAnIssueTheBrokerCouldNotRecordIsSaid(t *testing.T) {
+	s := newStartAgain(2)
+	s.refuse = true
+	out, err := s.run(t)
+	if err != nil {
+		t.Fatal(err)
+	}
+	contains(t, out, "Started 2 issues", "Maku could not record #101 (the database is down): do not start this plan again, it would be filed twice.")
+	if strings.Count(out, "could not record") != 1 {
+		t.Fatalf("the same warning more than once:\n%s", out)
+	}
+}
+
+// Another start would file again what the broker could not record: an error must not ask for one.
+func TestAStartThatMustNotBeRunAgainSaysSo(t *testing.T) {
+	for name, stop := range map[string]func(*startAgain){
+		"gh cannot file":  func(s *startAgain) { s.failAt = "slice 3" },
+		"gh cannot label": func(s *startAgain) { s.noLabel = 102 },
+	} {
+		t.Run(name, func(t *testing.T) {
+			s := newStartAgain(3)
+			s.refuse = true
+			stop(s)
+			out, err := s.run(t)
+			if err == nil || strings.Contains(err.Error(), "maku start --plan") {
+				t.Fatalf("the error asks to start again: %v", err)
+			}
+			contains(t, out, "do not start this plan again")
+		})
+	}
+}
--- a/internal/app/maku_test.go
+++ b/internal/app/maku_test.go
@@ -1479,6 +1479,8 @@ func TestTerminalStartPrintsTheCardAndAsks(t *testing.T) {
 				`"repository":"Smana/maku","title":"docs: fix dead install link","body":"## What is wrong\nDead link.",` +
 				`"activeChoice":{"name":"standard","ceilingUSD":5.10,"path":["implementer","reviewer","CI","merge gate"]},` +
 				`"plan":{"repository":"Smana/maku","budget":{"ceilingUSD":5.10},"issues":[{"index":1,"title":"docs: fix dead install link","body":"## What is wrong\nDead link.","outcome":"` + outcome + `"}]}}`
+		case "/api/handoffs/h1234567890/filed":
+			return http.StatusOK, `{"filed":[{"index":1,"issue":42,"url":"https://github.com/Smana/maku/issues/42"}]}`
 		default:
 			return http.StatusNotFound, `{"error":"not_found"}`
 		}
@@ -1508,7 +1510,7 @@ func TestTerminalStartPrintsTheCardAndAsks(t *testing.T) {
 	if err := r.Run(t.Context(), []string{"start", "--repository", "Smana/maku", "--workflow", "careful", "--plan-first", "fix the dead install link"}); err != nil {
 		t.Fatalf("maku start: %v", err)
 	}
-	wantPaths := []string{"/api/handoffs", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/check"}
+	wantPaths := []string{"/api/handoffs", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/filed"}
 	if !slices.Equal(seenPaths, wantPaths) {
 		t.Fatalf("paths = %v, want %v", seenPaths, wantPaths)
 	}
@@ -1877,6 +1879,8 @@ func TestTerminalStartFilesIntoAProject(t *testing.T) {
 						`"repository":"acme/web","title":"docs: fix dead install link","body":"## What is wrong\nDead link.",` + project + `,` +
 						`"activeChoice":{"name":"standard","ceilingUSD":5.10,"path":["implementer","reviewer","CI","merge gate"]},` +
 						`"plan":{"repository":"acme/web","budget":{"ceilingUSD":5.10},"issues":[{"index":1,"title":"docs: fix dead install link","body":"## What is wrong\nDead link."}]}}`
+				case "/api/handoffs/h1234567890/filed":
+					return http.StatusOK, `{"filed":[{"index":1,"issue":42,"url":"https://github.com/acme/web/issues/42"}]}`
 				case "/api/handoffs/h1234567890/links":
 					return http.StatusOK, `{` + project + `,"repository":"acme/web","issues":[{"issue":42,"link":"` + tc.link + `"}]}`
 				}
@@ -1893,10 +1897,10 @@ func TestTerminalStartFilesIntoAProject(t *testing.T) {
 			if err := r.Run(t.Context(), []string{"start", "--project", "acme/platform#412", "fix the dead install link"}); err != nil {
 				t.Fatalf("maku start: %v", err)
 			}
-			if want := []string{"/api/handoffs", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/links"}; !slices.Equal(paths, want) {
+			if want := []string{"/api/handoffs", "/api/handoffs/h1234567890/check", "/api/handoffs/h1234567890/filed", "/api/handoffs/h1234567890/links"}; !slices.Equal(paths, want) {
 				t.Fatalf("paths %v, want %v", paths, want)
 			}
-			if bodies[0]["project"] != "acme/platform#412" || fmt.Sprint(bodies[2]["issues"]) != "[42]" {
+			if bodies[0]["project"] != "acme/platform#412" || fmt.Sprint(bodies[2]) != "map[issue:42 slice:1]" || fmt.Sprint(bodies[3]["issues"]) != "[42]" {
 				t.Fatalf("bodies %v", bodies)
 			}
 			for _, want := range []string{"Project: SSO for tenants (acme/platform#412)", tc.want, "Filed and started https://github.com/acme/web/issues/42"} {
--- a/internal/maku/gh_test.go
+++ b/internal/maku/gh_test.go
@@ -5,6 +5,7 @@ package maku
 import (
 	"os"
 	"path/filepath"
+	"strings"
 	"testing"
 	"time"
 )
@@ -29,6 +30,36 @@ func TestGHFilesWithoutALabel(t *testing.T) {
 	}
 }
 
+// An issue is started once it has had factory/ready: the factory takes the label off when it takes the issue.
+func TestGHIssueStarted(t *testing.T) {
+	for _, tc := range []struct {
+		name, prints string
+		want         bool
+	}{
+		{"never labelled", "false\n", false},
+		{"labelled, and the label is gone", "true\n", true},
+		{"labelled on the second page of events", "false\ntrue\n", true},
+		{"no event at all", "", false},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			dir := t.TempDir()
+			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\nprintf '" + strings.ReplaceAll(tc.prints, "\n", "\\n") + "'\n"
+			if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
+				t.Fatal(err)
+			}
+			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
+			got, err := GHIssueStarted(t.Context(), "Smana/a", 7)
+			if err != nil || got != tc.want {
+				t.Fatalf("started = %v %v, want %v", got, err, tc.want)
+			}
+			args, _ := os.ReadFile(filepath.Join(dir, "args"))
+			if want := "api\n--paginate\nrepos/Smana/a/issues/7/events?per_page=100\n--jq\nany(.[]; .event == \"labeled\" and .label.name == \"factory/ready\")\n"; string(args) != want {
+				t.Fatalf("gh ran with %q, want %q", args, want)
+			}
+		})
+	}
+}
+
 func TestGHLabelArgs(t *testing.T) {
 	dir := t.TempDir()
 	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n"
````

- [ ] **Step 6: See them fail**

```bash
go test ./internal/app -run 'TestTheSameStartCommand|TestAFiledPlanWaits|TestAnIssueTheBroker|TestAStartThatMustNot' -count=1
```

Expected: the build fails with `r.IssueStarted undefined (type Maku has no field or method IssueStarted)`.

```bash
go test ./internal/maku -run TestGHIssueStarted -count=1
```

Expected: the build fails with `undefined: GHIssueStarted`.

- [ ] **Step 7: Ask, file the rest, tell**

````diff
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -299,11 +299,14 @@ type Maku struct {
 	// Tests stand in for the database.
 	DBBootstrap func(ctx context.Context, adminURL string, opts store.BootstrapOptions) (store.BootstrapResult, error)
 
-	// FileIssue, AddLabel and LabelIssue are `maku start`'s gh seams (nil: maku.GH, maku.GHAddLabel, maku.GHLabel).
+	// FileIssue, AddLabel, LabelIssue and IssueStarted are `maku start`'s gh seams (nil: maku.GH, maku.GHAddLabel,
+	// maku.GHLabel, maku.GHIssueStarted).
 	// Tests stand in for gh; none reaches GitHub.
 	FileIssue  maku.IssueFiler
 	AddLabel   maku.Labeler
 	LabelIssue maku.Labeler
+	// IssueStarted reads whether an issue has ever had factory/ready.
+	IssueStarted func(ctx context.Context, repo string, issue int) (bool, error)
 	// Approve posts the developer's approval of a head (maku approve); nil is maku.GHApprove.
 	Approve func(ctx context.Context, repo string, pr int, head string) error
 
@@ -1507,122 +1510,179 @@ func (r Maku) start(ctx context.Context, c maku.Client, args []string) error {
 	if tip := maku.HandoffTip(checked); tip != "" {
 		_, _ = fmt.Fprintln(r.Out, tip)
 	}
-	whole := maku.HandoffWholePlan(checked)
-	if n := maku.HandoffPlanIssues(checked); n > 1 {
-		if whole {
-			_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files all %d, in order.\n", n, n)
-		} else {
-			_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files the first.\n", n)
-		}
+	repoName := checked.Repository
+	if repoName == "" {
+		repoName = card.Repository
 	}
-	if whole {
-		for _, is := range maku.HandoffIssues(checked) {
+	issues := maku.HandoffIssues(checked)
+	filed, err := r.filedBefore(ctx, checked, repoName, issues)
+	if err != nil {
+		return err
+	}
+	question := "File and start? [y/N] "
+	switch n := maku.HandoffPlanIssues(checked); {
+	case len(filed) == len(issues):
+		return r.startFiled(ctx, checked, planID, repoName, filed)
+	case len(filed) > 0:
+		question = "File the rest and start? [y/N] "
+	case len(issues) > 1:
+		_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files all %d, in order.\n", n, n)
+	case n > 1:
+		_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files the first.\n", n)
+	}
+	for _, is := range issues {
+		if !slices.ContainsFunc(filed, func(f maku.FiledIssue) bool { return f.Index == is.Index }) {
 			_, _ = fmt.Fprintf(r.Out, "\n%s\n\n%s\n", maku.SafeText(is.Title), maku.SafeText(is.Body))
 		}
-	} else {
-		if checked.Title != "" {
-			_, _ = fmt.Fprintf(r.Out, "\n%s\n", maku.SafeText(checked.Title))
-		}
-		if checked.Body != "" {
-			_, _ = fmt.Fprintf(r.Out, "\n%s\n", maku.SafeText(checked.Body))
-		}
 	}
 
 	if p := checked.Project; p != nil {
 		_, _ = fmt.Fprintf(r.Out, "\nProject: %s (%s): each issue is linked under it once filed.\n", maku.SafeText(p.Title), p.Ref())
 	}
 
-	ask := r.asker()
-	if ask == nil {
-		return errors.New("start: a terminal is required to confirm filing; nothing was filed")
-	}
-	ok, err := ask("File and start? [y/N] ")
-	if err != nil {
+	if ok, err := r.confirmStart(question); err != nil || !ok {
 		return err
 	}
-	if !ok {
-		_, err = fmt.Fprintln(r.Out, "Nothing filed.")
-		return err
+	filed, untold, err := r.fileMissing(ctx, c, planID, repoName, issues, filed)
+	var urls []string
+	for _, f := range filed {
+		if !f.Before {
+			urls = append(urls, f.URL)
+		}
 	}
-
-	fileIssue := r.FileIssue
-	if fileIssue == nil {
-		fileIssue = maku.GH
+	if len(issues) > 1 {
+		for _, u := range urls {
+			_, _ = fmt.Fprintf(r.Out, "Filed %s\n", maku.SafeText(u))
+		}
 	}
-	addLabel := r.AddLabel
-	if addLabel == nil {
-		addLabel = maku.GHAddLabel
+	again := startAgainHint(planID)
+	if untold != "" { // another start would file an issue twice
+		_, _ = fmt.Fprintln(r.Out, maku.SafeText(untold))
+		again = ""
 	}
-	labelIssue := r.LabelIssue
-	if labelIssue == nil {
-		labelIssue = maku.GHLabel
+	r.linkToProject(ctx, c, planID, checked.Project, repoName, urls)
+	switch {
+	case err != nil && len(issues) == 1:
+		return fmt.Errorf("start: %w", err)
+	case err != nil:
+		return fmt.Errorf("start: filed %d of %d issues: %w%s", len(filed), len(issues), err, again)
 	}
+	return r.labelFiled(ctx, checked, again, repoName, filed)
+}
 
-	repoName := checked.Repository
-	if repoName == "" {
-		repoName = card.Repository
+// startAgainHint ends the error of a start that stopped in the middle.
+func startAgainHint(planID string) string { return " (run maku start --plan " + planID + " to go on)" }
+
+// filedBefore are those of issues that an earlier start of the plan filed, with whether each one is
+// started, and says so.
+func (r Maku) filedBefore(ctx context.Context, checked maku.HandoffCheckResponse, repo string, issues []maku.HandoffIssue) ([]maku.FiledIssue, error) {
+	filed := maku.HandoffFiled(checked, issues)
+	if len(filed) == 0 {
+		return nil, nil
 	}
-	link := func(urls []string) { r.linkToProject(ctx, c, planID, checked.Project, repoName, urls) }
-	if whole {
-		return r.startWholePlan(ctx, checked, repoName, fileIssue, addLabel, labelIssue, link)
+	started := r.IssueStarted
+	if started == nil {
+		started = maku.GHIssueStarted
 	}
-	issueURL, err := fileIssue(ctx, repoName, checked.Title, checked.Body)
-	if err != nil {
-		return fmt.Errorf("start: %w", err)
+	urls := make([]string, len(filed))
+	for i, f := range filed {
+		var err error
+		if filed[i].Started, err = started(ctx, repo, f.Issue); err != nil {
+			return nil, fmt.Errorf("start: read #%d: %w", f.Issue, err)
+		}
+		urls[i] = f.URL
 	}
-	link([]string{issueURL})
-	if !checked.CanStart {
-		_, err = fmt.Fprintf(r.Out, "Filed %s (not started: %s)\n", maku.SafeText(issueURL), maku.SafeText(maku.StartWhy(checked.CanStartWhy)))
+	_, _ = fmt.Fprintf(r.Out, "\nFiled already: %s\n", maku.SafeText(strings.Join(urls, ", ")))
+	return filed, nil
+}
+
+// startFiled starts what is left of a plan whose every issue is filed: the ones that never had factory/ready.
+func (r Maku) startFiled(ctx context.Context, checked maku.HandoffCheckResponse, planID, repo string, filed []maku.FiledIssue) error {
+	if !slices.ContainsFunc(filed, func(f maku.FiledIssue) bool { return !f.Started }) {
+		_, err := fmt.Fprintln(r.Out, "This plan is filed and started already.")
 		return err
 	}
-	n, err := maku.IssueNumber(issueURL, repoName)
-	if err != nil {
-		return fmt.Errorf("start: filed %s without labels: %w", maku.SafeText(issueURL), err)
-	}
-	for _, label := range maku.HandoffLabels(checked) {
-		if lerr := addLabel(ctx, repoName, n, label); lerr != nil {
-			return fmt.Errorf("start: filed %s without label %s: %w", maku.SafeText(issueURL), label, lerr)
+	if checked.CanStart {
+		if ok, err := r.confirmStart("Start what is not started yet? [y/N] "); err != nil || !ok {
+			return err
 		}
 	}
-	if lerr := labelIssue(ctx, repoName, n, "factory/ready"); lerr != nil {
-		return fmt.Errorf("start: filed %s without factory/ready: %w", maku.SafeText(issueURL), lerr)
-	}
-	_, err = fmt.Fprintf(r.Out, "Filed and started %s\n", maku.SafeText(issueURL))
-	return err
+	return r.labelFiled(ctx, checked, startAgainHint(planID), repo, filed)
 }
 
-// startWholePlan files every issue of a confirmed multi-issue plan in order, as maku mcp's start
-// tool does when the factory has wholePlans enabled, then labels each one to start it.
-func (r Maku) startWholePlan(ctx context.Context, checked maku.HandoffCheckResponse, repo string,
-	fileIssue maku.IssueFiler, addLabel, labelIssue maku.Labeler, link func(urls []string)) error {
-	filed, err := maku.HandoffFileWholePlan(ctx, checked, repo, fileIssue)
-	urls := make([]string, 0, len(filed))
-	for _, f := range filed {
-		_, _ = fmt.Fprintf(r.Out, "Filed %s\n", maku.SafeText(f.URL))
-		urls = append(urls, f.URL)
+// confirmStart asks the developer before anything is written to GitHub.
+func (r Maku) confirmStart(question string) (bool, error) {
+	ask := r.asker()
+	if ask == nil {
+		return false, errors.New("start: a terminal is required to confirm filing; nothing was filed")
 	}
-	link(urls)
-	if err != nil {
-		return fmt.Errorf("start: filed %d of %d issues: %w", len(filed), maku.HandoffPlanIssues(checked), err)
+	ok, err := ask(question)
+	if err == nil && !ok {
+		_, err = fmt.Fprintln(r.Out, "Nothing filed.")
 	}
+	return ok, err
+}
+
+// fileMissing files those of issues that before lacks with the developer's gh, and tells the broker each
+// one. untold is what to say when the broker could not keep one: the first, for all.
+func (r Maku) fileMissing(ctx context.Context, c maku.Client, planID, repo string, issues []maku.HandoffIssue, before []maku.FiledIssue) (filed []maku.FiledIssue, untold string, err error) {
+	file := r.FileIssue
+	if file == nil {
+		file = maku.GH
+	}
+	filed, err = maku.FileInOrder(ctx, repo, issues, before, file, func(f maku.FiledIssue) {
+		if terr := c.HandoffTold(ctx, planID, f.Index, f.Issue); terr != nil && untold == "" {
+			untold = fmt.Sprintf("Maku could not record #%d (%v): do not start this plan again, it would be filed twice.", f.Issue, terr)
+		}
+	})
+	return filed, untold, err
+}
+
+// labelFiled labels each filed issue that is not started, factory/ready last, when the developer may start
+// the factory. A label that fails stops it, and again is how its error says to go on.
+func (r Maku) labelFiled(ctx context.Context, checked maku.HandoffCheckResponse, again, repo string, filed []maku.FiledIssue) error {
+	first := maku.SafeText(filed[0].URL)
 	if !checked.CanStart {
-		_, err = fmt.Fprintf(r.Out, "Not started: %s\n", maku.SafeText(maku.StartWhy(checked.CanStartWhy)))
+		why := maku.SafeText(maku.StartWhy(checked.CanStartWhy))
+		if len(filed) == 1 {
+			_, err := fmt.Fprintf(r.Out, "Filed %s (not started: %s)\n", first, why)
+			return err
+		}
+		_, err := fmt.Fprintf(r.Out, "Not started: %s\n", why)
 		return err
 	}
+	add, ready := r.AddLabel, r.LabelIssue
+	if add == nil {
+		add = maku.GHAddLabel
+	}
+	if ready == nil {
+		ready = maku.GHLabel
+	}
 	for i, f := range filed {
+		if f.Started {
+			continue
+		}
 		if f.Issue <= 0 {
 			return fmt.Errorf("start: filed %s without labels: not an issue of %s", maku.SafeText(f.URL), repo)
 		}
 		for _, label := range maku.HandoffLabelsFor(checked, i) {
-			if lerr := addLabel(ctx, repo, f.Issue, label); lerr != nil {
-				return fmt.Errorf("start: filed %s without label %s: %w", maku.SafeText(f.URL), label, lerr)
+			if err := add(ctx, repo, f.Issue, label); err != nil {
+				return fmt.Errorf("start: filed %s without label %s: %w%s", maku.SafeText(f.URL), label, err, again)
 			}
 		}
-		if lerr := labelIssue(ctx, repo, f.Issue, "factory/ready"); lerr != nil {
-			return fmt.Errorf("start: filed %s without factory/ready: %w", maku.SafeText(f.URL), lerr)
+		if err := ready(ctx, repo, f.Issue, "factory/ready"); err != nil {
+			return fmt.Errorf("start: filed %s without factory/ready: %w%s", maku.SafeText(f.URL), err, again)
 		}
 	}
-	_, err = fmt.Fprintf(r.Out, "Started %d issues\n", len(filed))
+	if len(filed) == 1 {
+		did := "Filed and started"
+		if filed[0].Before {
+			did = "Started"
+		}
+		_, err := fmt.Fprintf(r.Out, "%s %s\n", did, first)
+		return err
+	}
+	_, err := fmt.Fprintf(r.Out, "Started %d issues\n", len(filed))
 	return err
 }
 
--- a/internal/maku/client.go
+++ b/internal/maku/client.go
@@ -1037,6 +1037,8 @@ type HandoffCheckResponse struct {
 	Repository      string                  `json:"repository"`
 	// WholePlans is the factory's human.intake.wholePlans: start files every issue of the plan.
 	WholePlans bool `json:"wholePlans,omitempty"`
+	// Filed are the plan's issues that are filed already, by this command, the web page or an agent.
+	Filed []FiledIssue `json:"filed,omitempty"`
 	// Project is the maku project the handoff files into; absent when it names none.
 	Project *HandoffProject `json:"project,omitempty"`
 	// Tip is one thing to try, from the last task that went badly on this repository.
@@ -1227,10 +1229,8 @@ func HandoffCard(checked HandoffCheckResponse) (roomview.WorkflowCard, string) {
 	}, outcomeNote
 }
 
-// HandoffLabels returns the non-ready labels (workflow:<name>, outcome) to apply before factory/ready.
-func HandoffLabels(checked HandoffCheckResponse) []string { return HandoffLabelsFor(checked, 0) }
-
-// HandoffLabelsFor returns the non-ready labels of the plan's issue i.
+// HandoffLabelsFor returns the labels (workflow:<name>, outcome) to put on the plan's issue i before
+// factory/ready.
 func HandoffLabelsFor(checked HandoffCheckResponse, i int) []string {
 	var view planView
 	if json.Unmarshal(checked.Plan, &view) != nil || i < 0 || i >= len(view.Issues) {
@@ -1247,36 +1247,57 @@ func HandoffPlanIssues(checked HandoffCheckResponse) int {
 	return len(view.Issues)
 }
 
-// HandoffIssue is one issue of a checked plan, as the terminal shows it before filing.
-type HandoffIssue struct{ Title, Body string }
+// HandoffIssue is one issue of a checked plan, as the terminal shows and files it.
+type HandoffIssue struct {
+	Index       int
+	Title, Body string
+	DependsOn   []int
+}
 
-// HandoffIssues lists the checked plan's issues in order.
+// HandoffIssues lists the issues a start of the checked plan files, in order: all of them when the
+// factory has wholePlans enabled, else the first.
 func HandoffIssues(checked HandoffCheckResponse) []HandoffIssue {
+	if !HandoffWholePlan(checked) {
+		return []HandoffIssue{{Index: 1, Title: checked.Title, Body: checked.Body}}
+	}
 	var view planView
 	_ = json.Unmarshal(checked.Plan, &view)
 	out := make([]HandoffIssue, 0, len(view.Issues))
-	for _, is := range view.Issues {
-		out = append(out, HandoffIssue{Title: is.Title, Body: is.Body})
+	for i, is := range view.Issues {
+		idx := is.Index
+		if idx == 0 {
+			idx = i + 1
+		}
+		out = append(out, HandoffIssue{Index: idx, Title: is.Title, Body: is.Body, DependsOn: is.DependsOn})
 	}
 	return out
 }
 
+// HandoffFiled are those of issues that an earlier start filed.
+func HandoffFiled(checked HandoffCheckResponse, issues []HandoffIssue) []FiledIssue {
+	var out []FiledIssue
+	for _, f := range checked.Filed {
+		if f.Issue > 0 && slices.ContainsFunc(issues, func(is HandoffIssue) bool { return is.Index == f.Index }) {
+			f.Before = true
+			out = append(out, f)
+		}
+	}
+	return out
+}
+
+// HandoffTold is POST /api/handoffs/{id}/filed: the developer's gh filed the plan's slice as issue, so a
+// later start files only the rest.
+func (c Client) HandoffTold(ctx context.Context, id string, slice, issue int) error {
+	var out struct{}
+	return c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/filed", map[string]int{"slice": slice, "issue": issue}, &out)
+}
+
 // HandoffWholePlan reports whether start files every issue of the checked plan: the factory has
 // wholePlans enabled and the plan holds more than one issue.
 func HandoffWholePlan(checked HandoffCheckResponse) bool {
 	return checked.WholePlans && HandoffPlanIssues(checked) > 1
 }
 
-// HandoffFileWholePlan files every issue of the checked plan on repo in order, the same way maku
-// mcp's start tool does. On an error it returns the issues filed before it.
-func HandoffFileWholePlan(ctx context.Context, checked HandoffCheckResponse, repo string, file IssueFiler) ([]FiledIssue, error) {
-	var view planView
-	if err := json.Unmarshal(checked.Plan, &view); err != nil {
-		return nil, fmt.Errorf("read the plan: %w", err)
-	}
-	return fileInOrder(ctx, repo, view, file)
-}
-
 // IssueNumber parses the issue number from a GitHub issue URL belonging to repo.
 func IssueNumber(issueURL, repo string) (int, error) {
 	return issueNumber(issueURL, repo)
--- a/internal/maku/issuefile.go
+++ b/internal/maku/issuefile.go
@@ -118,18 +118,23 @@ type FiledIssue struct {
 	// Link is the issue's link under the handoff's project: linked or project_link_failed.
 	// Absent when the handoff names no project.
 	Link string `json:"link,omitempty"`
+	// Before says an earlier start filed it, and Started that it has had factory/ready.
+	Before  bool `json:"-"`
+	Started bool `json:"-"`
 }
 
-// fileInOrder files every issue of view on repo in plan order, each body naming the filed issues
-// it waits for. Both start surfaces (maku mcp's start tool and the terminal maku start) file a
-// whole plan through it. On an error it returns the issues filed before it.
-func fileInOrder(ctx context.Context, repo string, view planView, file IssueFiler) ([]FiledIssue, error) {
-	filedByIdx := make(map[int]int, len(view.Issues))
-	entries := make([]FiledIssue, 0, len(view.Issues))
-	for i, is := range view.Issues {
+// FileInOrder files issues on repo in the plan's order, each body naming the filed issues it waits for,
+// and tells told each one as soon as GitHub has it. An issue of before, filed by an earlier start, is
+// not filed again. On an error it returns the issues filed until then.
+func FileInOrder(ctx context.Context, repo string, issues []HandoffIssue, before []FiledIssue, file IssueFiler, told func(FiledIssue)) ([]FiledIssue, error) {
+	filedByIdx := make(map[int]int, len(issues))
+	entries := make([]FiledIssue, 0, len(issues))
+	for _, is := range issues {
 		idx := is.Index
-		if idx == 0 {
-			idx = i + 1
+		if at := slices.IndexFunc(before, func(f FiledIssue) bool { return f.Index == idx }); at >= 0 {
+			filedByIdx[idx] = before[at].Issue
+			entries = append(entries, before[at])
+			continue
 		}
 		var deps []int
 		for _, depIdx := range is.DependsOn {
@@ -146,10 +151,28 @@ func fileInOrder(ctx context.Context, repo string, view planView, file IssueFile
 			filedByIdx[idx] = num
 		}
 		entries = append(entries, FiledIssue{Index: idx, URL: u, Issue: num, DependsOn: deps})
+		if num > 0 {
+			told(entries[len(entries)-1])
+		}
 	}
 	return entries, nil
 }
 
+// GHIssueStarted reports whether the issue has ever had factory/ready, read with the developer's gh. It reads
+// the issue's events, not its labels: the factory takes the label off when it takes the issue.
+func GHIssueStarted(ctx context.Context, repo string, issue int) (bool, error) {
+	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
+	defer cancel()
+	cmd := exec.CommandContext(ctx, "gh", "api", "--paginate", "repos/"+repo+"/issues/"+strconv.Itoa(issue)+"/events?per_page=100", //nolint:gosec // gh, with a checked repository and a number, never through a shell
+		"--jq", `any(.[]; .event == "labeled" and .label.name == "factory/ready")`) // one answer a page
+	var out, errOut bytes.Buffer
+	cmd.Stdout, cmd.Stderr = &capped{b: &out}, &capped{b: &errOut}
+	if err := cmd.Run(); err != nil {
+		return false, fmt.Errorf("gh api events: %w: %s", err, OneLine(errOut.String()))
+	}
+	return slices.Contains(strings.Fields(out.String()), "true"), nil
+}
+
 // issueURL is the shape of the URL gh prints for an issue.
 var issueURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/([1-9][0-9]{0,8})$`)
 
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -203,7 +203,7 @@ Each command sends its room act over the room's connection, prints one line sayi
 next, and prints the refusal's sentence on a refusal (such as `act_not_enabled` when the broker's
 `human.roomActs` does not include the act):
 
-- `maku start --plan <id>` — opens the stored handoff plan `<id>`, prompts to confirm on a terminal, and files and starts it with your own `gh`. Also printed by `start` when a coding agent cannot show confirmation forms.
+- `maku start --plan <id>` — opens the stored handoff plan `<id>`, prompts to confirm on a terminal, and files and starts it with your own `gh`. Also printed by `start` when a coding agent cannot show confirmation forms. Run again after a failure, it files only the issues that are not filed yet and labels only those that are not started.
 - `maku answer <task> "<one line>"` — answers a task's open question. Multi-line answers are refused locally before sending; the factory appends the decision record to `## Decisions` on the issue (an answer to the intake acceptance question also becomes the issue's `## Acceptance check` section, so the restarted task does not ask it again) and restarts the task for a maintainer (or waits for a maintainer for an issue author).
 - `maku split accept|decline <task>` — accepts a proposed split (parts open one at a time, charged to you) or declines it to run the task whole (maintainers with write only).
 - `maku plan approve|split <task>` — approves a proposed plan to start implementation, or splits it into parts (issue author or maintainer with write).
````

- [ ] **Step 8: See them pass**

```bash
go test ./internal/app ./internal/maku -run 'Start|Terminal|Handoff|Maku' -count=1
```

- [ ] **Step 9: Commit**

```bash
git add internal/humanapi internal/maku internal/app website/content/docs/reference
git commit -m "fix(cli): maku start files only what is missing"
```

## Task 5: The page shows what is filed

**Files:**
- Modify: `web/src/newtask.ts`, `website/content/docs/use/interfaces/web-ui.md`, `internal/humanapi/ui/dist/assets/app.js` (generated)
- Test: `web/test/newtask.test.ts`

**Interfaces:**
- Consumes: the check's `filed` (task 2) and the refusals `start_failed`, `start_unrecorded`, `start_running`
- Produces: nothing another task uses

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -385,6 +385,88 @@ describe("newTaskForm", () => {
   });
 });
 
+describe("a plan is filed once", () => {
+  const filedAs = (n: number) => ({ index: n - 100, issue: n, url: `https://github.com/acme/web/issues/${n}` });
+  const issues = [1, 2, 3].map((n) => ({ index: n, title: `web: slice ${n}`, body: `## Goal\nPart ${n}.`, dependsOn: n > 1 ? [n - 1] : [] }));
+  // broker keeps what is filed; start answers once per press, in order.
+  const broker = (filed: number[], ...starts: { status: number; body: unknown; filed: number[] }[]) =>
+    vi.fn(async (url: string) => {
+      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
+      if (url === "/api/handoffs/h1/check") {
+        return jsonResp({
+          id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, maintainer: true, workflow: "standard",
+          repository: "acme/web", wholePlans: true, issues, filed: filed.map(filedAs),
+          workflowChoices: [{ name: "standard" }, { name: "careful" }], defaultChoice: { name: "standard" },
+          plan: { repository: "acme/web", budget: { ceilingUSD: 15.3 }, issues },
+        });
+      }
+      const next = starts.shift();
+      if (url !== "/api/handoffs/h1/start" || !next) return jsonResp({ error: "not_found" }, 404);
+      filed = next.filed;
+      return jsonResp(next.body, next.status);
+    });
+  const planned = async (get: ReturnType<typeof broker>) => {
+    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
+    document.body.replaceChildren(root);
+    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "three slices";
+    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
+    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
+    return root;
+  };
+  const start = (root: HTMLElement) => root.querySelector('button[data-act="start-task"]') as HTMLButtonElement | null;
+
+  it("says what is filed after a start GitHub stopped, and files the rest", async () => {
+    const root = await planned(broker([],
+      { status: 503, filed: [101, 102], body: { error: "start_failed", message: "2 of 3 issues are filed: #101 and #102. GitHub did not take the next one. Start again to file the rest." } },
+      { status: 201, filed: [101, 102, 103], body: { repository: "acme/web", issue: 101, url: filedAs(101).url, viewer: "dev", issues: [101, 102, 103].map(filedAs) } },
+    ));
+    expect(start(root)?.textContent).toBe("Start all 3");
+    expect(root.querySelector(".new-task-filed")).toBeNull();
+    start(root)!.click();
+
+    await vi.waitFor(() => expect(start(root)?.textContent).toBe("File the rest"));
+    const filed = root.querySelector(".new-task-filed")!;
+    expect(filed.textContent).toBe("2 of 3 issues are filed: #101 ↗ and #102 ↗.");
+    expect([...filed.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([filedAs(101).url, filedAs(102).url]);
+    // The links above say which: the sentence beside the button does not say it again.
+    expect(root.querySelector(".notice")?.textContent).toBe("GitHub did not take the next issue.");
+    expect(start(root)!.nextElementSibling?.className).toBe("notice");
+    expect(document.activeElement).toBe(start(root));
+    expect([...root.querySelectorAll(".new-task-draft h3")].map((h) => h.textContent)).toEqual(["web: slice 3"]);
+    expect(root.querySelector(".new-task-options")).toBeNull(); // a plan with a filed issue does not change
+
+    start(root)!.click();
+    await vi.waitFor(() => expect(start(root)).toBeNull());
+    expect(root.querySelector(".new-task-filed")?.textContent).toBe("Filed and started #101 ↗, #102 ↗, #103 ↗ on acme/web.");
+  });
+
+  it("shows a filed plan's issues, and no Start", async () => {
+    const root = await planned(broker([101, 102, 103]));
+    expect(root.querySelector(".new-task-filed")?.textContent).toBe("This plan is filed: #101 ↗, #102 ↗ and #103 ↗.");
+    expect(start(root)).toBeNull();
+    expect(root.querySelector(".new-task-draft")).toBeNull();
+    expect(root.querySelector(".new-task-options")).toBeNull();
+  });
+
+  it("keeps the broker's own sentence for any other refusal", async () => {
+    const message = "This plan is already being started. Open it again in a moment.";
+    const root = await planned(broker([], { status: 409, filed: [101], body: { error: "start_running", message } }));
+    start(root)!.click();
+    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toBe("1 of 3 issues is filed: #101 ↗."));
+    expect(root.querySelector(".notice")?.textContent).toBe(message);
+  });
+
+  it("does not call an issue an earlier start filed unlinked", async () => {
+    const project = { id: "k3f7a2qz", title: "SSO", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412 };
+    const root = await planned(broker([101], { status: 201, filed: [101, 102, 103], body: {
+      repository: "acme/web", issue: 101, url: filedAs(101).url, viewer: "dev", project,
+      issues: [filedAs(101), { ...filedAs(102), link: "linked" }, { ...filedAs(103), link: "linked" }],
+    } }));
+    start(root)!.click();
+    await vi.waitFor(() => expect(root.querySelector(".new-task-filed-project")?.textContent).toBe("Filed under the project SSO ↗."));
+  });
+});
+
 describe("newTaskForm repository picker", () => {
   it("offers every served repository, beside the rooms' ones", async () => {
     const get = vi.fn(async (url: string) => {
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/newtask.test.ts
```

Expected: 4 failed, 35 passed. The first is `expected 'Start all 3' to be 'File the rest'`.

- [ ] **Step 3: Show it**

After one of the three refusals the form asks for the plan again, because GitHub may have taken some of the issues. For any other refusal the plan stays as it is.

````diff
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -94,6 +94,7 @@ interface HandoffCheckResponse {
   body?: string;
   repository?: string;
   project?: HandoffProject;
+  filed?: FiledIssue[]; // filed already, by an earlier start from anywhere: a start files only the rest
   tip?: Tip;
   plan?: {
     repository?: string;
@@ -102,6 +103,12 @@ interface HandoffCheckResponse {
   };
 }
 
+interface FiledIssue {
+  index: number;
+  issue: number;
+  url: string;
+}
+
 interface HandoffStartIssue {
   index: number;
   issue: number;
@@ -135,6 +142,9 @@ interface RefusalBody {
   message?: string;
 }
 
+// The refusals of a start that may have filed some of the plan's issues before it stopped.
+const STOPPED = new Set(["start_failed", "start_unrecorded", "start_running"]);
+
 function outcomeWords(outcome?: string): string {
   switch (outcome) {
     case "plan-first":
@@ -558,9 +568,24 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     return draft;
   };
 
+  // What is filed of a plan, with links: "2 of 3 issues are filed: #101 and #102."
+  const filedLine = (filed: FiledIssue[], total: number): HTMLElement => {
+    const said = filed.length >= total ? "This plan is filed: " : `${filed.length} of ${total} issues ${filed.length > 1 ? "are" : "is"} filed: `;
+    const line = el("p", { className: "new-task-filed", textContent: said });
+    filed.forEach((f, i) => {
+      if (i > 0) line.append(i === filed.length - 1 ? " and " : ", ");
+      line.append(outLink(`#${f.issue}`, f.url));
+    });
+    line.append(".");
+    return line;
+  };
+
   const renderChecked = (checked: HandoffCheckResponse, arrived: boolean) => {
     currentChecked = checked;
-    plan = checked.id;
+    const filed = checked.filed ?? [];
+    const total = checked.wholePlans ? Math.max(checked.issues?.length ?? 0, 1) : 1;
+    const allFiled = filed.length >= total;
+    plan = allFiled ? "" : checked.id; // a filed plan is done with: the next visit starts afresh
     keep();
     preview.hidden = false;
     const head = el("h3", { className: "new-task-plan-title", textContent: "The plan", tabIndex: -1 });
@@ -570,14 +595,25 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     const issue = checked.plan?.issues?.[0];
     const repoName = checked.repository || checked.plan?.repository;
     const multiSlices = checked.wholePlans && (checked.issues?.length ?? 0) > 1 ? checked.issues! : null;
+    if (filed.length > 0) kids.push(filedLine(filed, total));
+    if (allFiled) {
+      kids.push(stale);
+      preview.replaceChildren(...kids);
+      checkStale();
+      if (arrived) focusOn(head);
+      return;
+    }
     if (multiSlices) {
-      kids.push(
-        el("p", {
-          className: "hint new-task-slice-summary",
-          textContent: `${multiSlices.length} pull requests will be filed in order on ${repoName ?? "this repository"}.`,
-        }),
-      );
+      if (filed.length === 0) {
+        kids.push(
+          el("p", {
+            className: "hint new-task-slice-summary",
+            textContent: `${multiSlices.length} pull requests will be filed in order on ${repoName ?? "this repository"}.`,
+          }),
+        );
+      }
       for (const s of multiSlices) {
+        if (filed.some((f) => f.index === s.index)) continue;
         const deps = s.dependsOn?.length ? ` · waits for ${s.dependsOn.map((d) => `#${d}`).join(", ")}` : "";
         kids.push(renderDraft(undefined, s.title, s.body, `Slice ${s.index} of ${multiSlices.length}${deps}`));
       }
@@ -593,6 +629,34 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
       }));
     }
 
+    // A plan with a filed issue does not change any more.
+    if (filed.length === 0) kids.push(planOptions(checked));
+
+    const actions = el("div", { className: "new-task-actions" });
+    const unlinked = checked.linked === false || checked.canStartWhy === "not_linked";
+    if (unlinked) {
+      actions.append(linkGitHubNotice());
+    } else if (!checked.canStart) {
+      actions.append(el("p", { className: "hint", textContent: startRefusalCopy(checked.canStartWhy) }));
+    } else {
+      const startLabel = filed.length > 0 ? "File the rest" : multiSlices ? `Start all ${multiSlices.length}` : "Start";
+      const startBtn = button(startLabel, "start-task", () => {
+        if (busy || !currentChecked || request() !== asked) return;
+        const { id, hash } = currentChecked;
+        void waiting(startBtn, "Starting…", () => startHandoff(id, hash, startBtn)).then(checkStale);
+      });
+      startBtn.classList.add("primary");
+      actions.append(startBtn);
+    }
+    kids.push(stale, actions);
+    preview.replaceChildren(...kids);
+    checkStale();
+    if (arrived) focusOn(head);
+  };
+
+  // The two choices a plan still has before anything of it is filed: its workflow and "Plan first".
+  const planOptions = (checked: HandoffCheckResponse): HTMLElement => {
+    const issue = checked.plan?.issues?.[0];
     const opts = el("div", { className: "new-task-options" });
     const choices = checked.workflowChoices ?? [];
     const defaultWF = checked.defaultChoice?.name || checked.workflow || "";
@@ -622,28 +686,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     const planFirstLabel = el("label", { className: "new-task-check" });
     planFirstLabel.append(planFirstInput, " Plan first");
     opts.append(planFirstLabel);
-    kids.push(opts);
-
-    const actions = el("div", { className: "new-task-actions" });
-    const unlinked = checked.linked === false || checked.canStartWhy === "not_linked";
-    if (unlinked) {
-      actions.append(linkGitHubNotice());
-    } else if (!checked.canStart) {
-      actions.append(el("p", { className: "hint", textContent: startRefusalCopy(checked.canStartWhy) }));
-    } else {
-      const startLabel = multiSlices ? `Start all ${multiSlices.length}` : "Start";
-      const startBtn = button(startLabel, "start-task", () => {
-        if (busy || !currentChecked || request() !== asked) return;
-        const { id, hash } = currentChecked;
-        void waiting(startBtn, "Starting…", () => startHandoff(id, hash, startBtn)).then(checkStale);
-      });
-      startBtn.classList.add("primary");
-      actions.append(startBtn);
-    }
-    kids.push(stale, actions);
-    preview.replaceChildren(...kids);
-    checkStale();
-    if (arrived) focusOn(head);
+    return opts;
   };
 
   const checkHandoff = async (id: string, body: { workflow?: string; outcome?: string } = {}, arrived = false) => {
@@ -745,7 +788,15 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
           renderNotLinked();
           return;
         }
-        showNotice(ref.message || `Could not start the task (${r.status}).`, near);
+        let said = ref.message;
+        let beside = near;
+        if (ref.error && STOPPED.has(ref.error)) {
+          await checkHandoff(id); // GitHub has some of the issues: the plan shows which, with links
+          if (ref.error === "start_failed" && currentChecked?.filed?.length) said = "GitHub did not take the next issue.";
+          beside = preview.querySelector<HTMLElement>('button[data-act="start-task"]') ?? near;
+          if (beside) focusOn(beside);
+        }
+        showNotice(said || `Could not start the task (${r.status}).`, beside);
         return;
       }
       const started = (await r.json()) as HandoffStartResponse;
@@ -765,7 +816,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
       if (started.project) {
         const name = started.project.title || started.project.id;
         const all = started.issues && started.issues.length > 1 ? started.issues : [{ issue: started.issue, url: started.url, link: started.link }];
-        const failed = all.filter((it) => it.link !== "linked");
+        const failed = all.filter((it) => it.link === "project_link_failed"); // one filed by an earlier start says nothing
         const note = el("p", { className: "new-task-filed-project" });
         if (failed.length === 0) {
           note.append("Filed under the project ", outLink(name, started.project.url), ".");
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -83,6 +83,9 @@ that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a ba
    broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.
 4. The form then links the task's room as soon as the list has it.
 
+If GitHub stops in the middle of a plan, the form shows the issues it has, with links, and the button
+becomes **File the rest**. A plan is filed once: pressing Start again never files an issue twice.
+
 Nothing runs before you press Start. If you change the request after Plan, the plan is marked out of
 date and Start waits for a new one.
 
````

- [ ] **Step 4: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/newtask.test.ts && npm run build
```

- [ ] **Step 5: Look at it**

`web/preview` has no page for this form, so make a throwaway one. Do not commit it.

`web/preview/filed.ts`:

```ts
import { newTaskForm } from "../src/newtask";
import { mountShell } from "../src/shell";
import { initTheme } from "../src/theme";

const gh = (n: number) => `https://github.com/acme/api/issues/${n}`;
const issues = [1, 2, 3].map((n) => ({ index: n, title: `auth: slice ${n}`, body: `## Goal\nSlice ${n}.`, dependsOn: n > 1 ? [n - 1] : [] }));
const checked = { id: "h1", hash: "sha256:1", canStart: true, linked: true, workflow: "standard", wholePlans: true, repository: "acme/api", issues,
  plan: { repository: "acme/api", budget: { ceilingUSD: 15.3 }, issues } };
let presses = 0; // the first press stops at the third issue, the next one files it
const get = (async (input: RequestInfo | URL) => {
  const url = String(input), json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
  if (url.endsWith("/check")) return json(presses ? { ...checked, filed: [1, 2].map((n) => ({ index: n, issue: 100 + n, url: gh(100 + n) })) } : checked);
  if (url.endsWith("/start")) {
    return ++presses === 1 ? json({ error: "start_failed", message: "" }, 503)
      : json({ repository: "acme/api", issue: 101, url: gh(101), issues: [1, 2, 3].map((n) => ({ index: n, issue: 100 + n, url: gh(100 + n) })) }, 201);
  }
  if (url === "/api/handoffs") return json({ id: "h1", ready: true, repository: "acme/api" });
  return json([]);
}) as typeof fetch;

const shell = mountShell(document.getElementById("app")!, { section: "rooms", title: "Rooms", get, theme: initTheme() });
const form = newTaskForm(get, ["acme/api"]);
shell.main.append(form);
form.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Check the tenant's token on every route.";
form.querySelector("form")!.requestSubmit();
```

```bash
cd web
cat > preview/filed.html <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/src/app.css">
<body><div id="app"></div><script type="module" src="/preview/filed.js"></script></body>
</html>
HTML
npx esbuild preview/filed.ts --bundle --format=esm --target=es2022 --outdir=preview
node preview/serve.mjs   # then open http://127.0.0.1:4180/preview/filed.html
```

Press **Start all 3**, then **File the rest**. Check in light, in dark and at 390 px: the line with its two links, the button, the red sentence beside it, and the three links after the second press. Then stop the server and remove the three files:

```bash
rm web/preview/filed.ts web/preview/filed.html web/preview/filed.js
```

- [ ] **Step 6: Commit**

```bash
git add web/src/newtask.ts web/test/newtask.test.ts internal/humanapi/ui/dist website/content/docs/use/interfaces/web-ui.md
git commit -m "feat(web): show what is filed of a plan, and file the rest"
```

## Task 6: Two date tests read the clock they are given

Since 1 January 2027, two tests of `web/test/class-card.test.ts` fail on `f206a52d` itself, and `task check` with them. They write the date they expect with today's year, while the page they test has a clock in 2026. This has nothing to do with plans: it is here because this is the first pull request of the series. If `main` has the repair already, skip this task.

**Files:**
- Test: `web/test/class-card.test.ts`

**Interfaces:**
- Consumes: `absoluteTime(iso: string, now: number = Date.now()): string` in `web/src/format.ts`, as it is
- Produces: nothing

- [ ] **Step 1: See them fail**

```bash
cd web && npx vitest run test/class-card.test.ts
```

Expected: 2 failed, 49 passed. The first says `expected '8 Dec, 10:00' to be '8 Dec 2026, 10:00'`; the hour follows your time zone.

- [ ] **Step 2: Give them the page's clock**

````diff
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -158,7 +158,7 @@ describe("a class card", () => {
     expect(c.querySelector(".class-promotions time")?.getAttribute("datetime")).toBe("2026-11-09");
     const until = c.querySelector(".class-exceptions time")!;
     expect(c.querySelector(".class-exceptions")?.textContent).toContain(` until ${until.textContent}.`);
-    expect(until.textContent).toBe(absoluteTime("2026-12-08T09:00:00Z"));
+    expect(until.textContent).toBe(absoluteTime("2026-12-08T09:00:00Z", now()));
     expect(classCard(p.report.classes[0], { ...ctx(p), now: () => Date.parse("2027-01-01T00:00:00Z") }).querySelector(".class-exceptions")?.textContent)
       .toContain(", expired 23 d ago.");
     p.promotions[0] = { ...p.promotions[0], threshold: 12, exceptionId: "e1" };
@@ -412,7 +412,7 @@ describe("a class card", () => {
     const last = classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last")!;
     expect(last.textContent).toBe("Last decision: would merge (nothing held it), 3 h ago");
     expect(last.querySelector("time")?.getAttribute("datetime")).toBe("2026-11-10T00:00:00Z");
-    expect(last.querySelector("time")?.title).toBe(absoluteTime("2026-11-10T00:00:00Z"));
+    expect(last.querySelector("time")?.title).toBe(absoluteTime("2026-11-10T00:00:00Z", now()));
     for (const [at, words] of [["2026-11-10T02:59:30Z", "just now"], ["2026-11-10T02:15:00Z", "45 min ago"], ["2026-11-09T03:00:00Z", "1 d ago"], ["2026-11-01T00:00:00Z", "9 d ago"], ["not a time", "not a time"]]) {
       p.report.repositoryStatus.status.classes![0].lastDecisionAt = at;
       expect(classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last time")?.textContent).toBe(words);
````

- [ ] **Step 3: See them pass**

```bash
cd web && npx vitest run test/class-card.test.ts
```

- [ ] **Step 4: Commit**

```bash
git add web/test/class-card.test.ts
git commit -m "test(web): compare a date with the page's clock, not today's"
```

## Task 7: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `fix: file each issue of a plan once`

Description:

> Pressing Start twice on a plan filed every issue again, and each copy ran and cost money.
>
> The broker now keeps which issues of a plan are filed. A second Start, from the page, from a coding agent or from `maku start`, files only what is missing. If GitHub stops in the middle, the page shows the issues it has and the button becomes "File the rest".
>
> - One migration adds the table `handoff_slices`. It is additive: an older broker ignores it.
> - A plan with a filed issue can no longer change. Send a new one.
> - `POST /api/handoffs/{id}/filed` is new: `maku start` uses it to name the issue that your own `gh` filed.
> - Two tests of the repository page failed since 1 January, because they compared a date of 2026 with today's year. They now read the page's clock.

## Deviations and choices

| Point | What the plan does |
|---|---|
| An issue found more than two minutes after it was created | It is recorded, but that press stops and says a maintainer must label it. The factory waits two minutes for a start record (`handoffGrace`), and has refused the label by then |
| A change of workflow or of "Plan first" on a plan with a filed issue | Refused, as an answer is. The issues already carry their labels |
| `maku start` keeps using your own `gh` | It asks the broker what is filed, adds the labels a stopped start left out, and warns once if the broker cannot record a number (an older broker cannot). It then no longer says to run it again, since that would file the issue twice |
| `maku start` beside another start at the same moment | It holds no slice while your `gh` files, so the page and a terminal can still file the same issue at the same moment. One after the other, they cannot |
| An issue that had `factory/ready` once | It counts as started, also after someone stopped its task. To run it again, use `maku retry` or the label |
| Numbers that `maku start` sends | They only stop a second filing. The factory never reads them, so nobody can start a task by naming an issue |
| Where the search looks | The newest 30 issues and pull requests that this App opened in the repository since the first try. An issue that another slice already holds is never taken |
| A project link that failed in a press that then stopped | It is only in the log. GitHub refuses a second link, so a later press links only the issues it files |
| `handoff_slices` | It goes with its handoff, 24 hours after the plan was made. After that the plan cannot be started at all |
