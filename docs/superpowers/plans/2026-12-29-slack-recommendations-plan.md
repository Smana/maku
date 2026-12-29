# Slack Recommendations Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Slack asks what went wrong at most once a day and says how to stop, and a channel gets a line with no count.

**Architecture:** The broker claims the day and the task in one SQL statement, so the App keeps no state. The weekly line asks the broker one yes or no for each repository.

**Tech Stack:** Go, Postgres with Atlas migrations, Slack Block Kit.

**Spec:** [2026-12-29-slack-recommendations-design.md](../specs/2026-12-29-slack-recommendations-design.md)

**How to read the diffs:** they were applied and tested in this order in a throwaway copy, starting from the end of plan B. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- One heavy command at a time: `task check`, Go suites, image builds. Put them under a memory cap: `systemd-run --user --scope -q -p MemoryMax=6G env GOFLAGS=-p=4 GOMEMLIMIT=3GiB <command>`.
- Never run a command with `HOME=...` or `env -i`.
- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Links out of the app go through `outLink` (`web/src/links.ts`).
- Commit messages and pull request text are in English, with no co-author line.
- Logs, metrics and errors never hold a person, an answer, or a request's own text.
- Store tests need Docker. Lint only through `task lint`.
- One private message in 24 hours for each person, and one for each task.
- The words are those of `web/src/advice.ts`; a test compares them.
- `maku-slack` links no Kubernetes package: `hack/slackdeps.sh`.
- No count, name or problem in the weekly line.

## Before you start

[Plan A](2026-12-29-recommendations-repairs-plan.md) and [plan B](2026-12-29-repository-suggestions-plan.md) must be merged. One branch from `main`, one pull request. Upgrade the factory and the broker before `maku-slack`.

## Task 1: The broker decides, once a day

**Files:**
- Modify: `internal/humanapi/advice.go`
- Test: `internal/humanapi/advice_digest_test.go`
- Test: `internal/humanapi/advice_dm_test.go`
- Test: `internal/humanapi/advice_test.go`
- Modify: `internal/humanapi/server.go`
- Modify: `internal/store/advice.go`
- Test: `internal/store/advice_dm_test.go`
- Create: `internal/store/migrations/20261229120000_advice_dm.sql`
- Modify: `internal/store/migrations/atlas.sum`
- Test: `internal/store/migrations/embed_test.go`
- Modify: `internal/store/migrations/kustomization.yaml`

**Interfaces:**
- Consumes: nothing from plans A or B
- Produces: `store.DMEvery`; `(*Store).ClaimAdviceDM(ctx, principal, room, now) (bool, error)`; `POST /api/rooms/{id}/advice/dm?user=` → `{"ask": bool, "why"?}`; the test helpers `asSlack` and `slackAdvice`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/advice_digest_test.go
+++ b/internal/humanapi/advice_digest_test.go
@@ -100,33 +100,7 @@ func TestAdviceDigestMaintainerOnlyAndAggregateOnly(t *testing.T) {
 }
 
 func TestAdviceDelegatedChatCaller(t *testing.T) {
-	st := newFakeAdvice()
-	r := repoRoom(roomID, "acme/web")
-	r.Spec.Owner = "human:dev1"
-	r.Spec.DataClass = "public"
-	entries := mustCatalogue(t)
-	slackPrincipal := authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}
-
-	e := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
-		s.Rooms = roomClient(t, r)
-		v.evs = []envelope.Event{{
-			V: 1, Seq: 1, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now().UTC(),
-			Payload: envelope.TaskStatePayload(closedUnmerged()),
-		}}
-		s.Advice, s.AdviceEntries = st, entries
-		s.Sponsored = fakeStaticAuth{p: slackPrincipal}
-		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
-		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{
-			"slack|T01ABC|U01DEV":  "dev1",
-			"slack|T01ABC|U02PEER": "dev2",
-		}}
-		s.ChatProof = &ChatProof{
-			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC", AllowPrivateRepos: false}},
-			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
-		}
-	})
-
-	h := http.Header{"Authorization": {"Bearer slack-tok"}}
+	e, h := slackAdvice(t, newFakeAdvice(), "public", closedUnmerged()), asSlack
 	// Missing ?user= is refused.
 	if code, _ := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", h); code != http.StatusForbidden {
 		t.Fatalf("missing user: got %d, want 403", code)
@@ -148,28 +122,11 @@ func TestAdviceDelegatedChatCaller(t *testing.T) {
 	}
 
 	// Lock 3: internal/private room with AllowPrivateRepos=false returns ask=false on GET and 403 on POST.
-	privRoom := repoRoom("bbbbbbbb", "acme/web")
-	privRoom.Spec.Owner = "human:dev1"
-	privRoom.Spec.DataClass = "internal"
-	ePriv := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
-		s.Rooms = roomClient(t, privRoom)
-		v.evs = []envelope.Event{{
-			V: 1, Seq: 1, RoomID: "bbbbbbbb", Type: envelope.StateChanged, TS: time.Now().UTC(),
-			Payload: envelope.TaskStatePayload(closedUnmerged()),
-		}}
-		s.Advice, s.AdviceEntries = newFakeAdvice(), entries
-		s.Sponsored = fakeStaticAuth{p: slackPrincipal}
-		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
-		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{"slack|T01ABC|U01DEV": "dev1"}}
-		s.ChatProof = &ChatProof{
-			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC", AllowPrivateRepos: false}},
-			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
-		}
-	})
-	if code, body := doReq(t, ePriv, http.MethodGet, "/api/rooms/bbbbbbbb/advice?user=U01DEV", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
+	ePriv := slackAdvice(t, newFakeAdvice(), "internal", closedUnmerged())
+	if code, body := doReq(t, ePriv, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U01DEV", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
 		t.Fatalf("Lock 3 GET: %d %s", code, body)
 	}
-	if code, _ := doReq(t, ePriv, http.MethodPost, "/api/rooms/bbbbbbbb/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusForbidden {
+	if code, _ := doReq(t, ePriv, http.MethodPost, "/api/rooms/"+roomID+"/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusForbidden {
 		t.Fatalf("Lock 3 POST: %d, want 403", code)
 	}
 }
--- /dev/null
+++ b/internal/humanapi/advice_dm_test.go
@@ -0,0 +1,96 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"net/http"
+	"strings"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/fanout"
+)
+
+// asSlack is the Slack App's own token.
+var asSlack = http.Header{"Authorization": {"Bearer slack-tok"}}
+
+// slackAdvice is an ended task of dev1's on acme/web, on an install whose Slack App serves that repository,
+// public ones only, and where U01DEV is linked to dev1 and U02PEER to dev2.
+func slackAdvice(t *testing.T, st *fakeAdvice, dataClass string, f envelope.TaskFacts) env {
+	t.Helper()
+	r := repoRoom(roomID, "acme/web")
+	r.Spec.Owner = "human:dev1"
+	r.Spec.DataClass = dataClass
+	entries := mustCatalogue(t)
+	return setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
+		s.Rooms = roomClient(t, r)
+		v.evs = []envelope.Event{{
+			V: 1, Seq: 1, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now().UTC(),
+			Payload: envelope.TaskStatePayload(f),
+		}}
+		s.Advice, s.AdviceEntries = st, entries
+		s.Sponsored = fakeStaticAuth{p: authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}}
+		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
+		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{"slack|T01ABC|U01DEV": "dev1", "slack|T01ABC|U02PEER": "dev2"}}
+		s.ChatProof = &ChatProof{
+			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC"}},
+			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
+		}
+	})
+}
+
+func TestTheSlackAppAsksOncePerTask(t *testing.T) {
+	const no = `{"ask":false}`
+	dm := "/api/rooms/" + roomID + "/advice/dm"
+	st := newFakeAdvice()
+	e := slackAdvice(t, st, "public", closedUnmerged())
+	for _, c := range []struct {
+		name, path string
+		h          http.Header
+		code       int
+		body       string
+	}{
+		{"no person named", dm, asSlack, http.StatusForbidden, ""},
+		{"a person signed in on the web", dm, header("dev1"), http.StatusForbidden, ""},
+		{"somebody else's task", dm + "?user=U02PEER", asSlack, http.StatusOK, no},
+		{"who started it", dm + "?user=U01DEV", asSlack, http.StatusOK, `{"ask":true,"why":"closed"}`},
+		{"the same task, delivered twice", dm + "?user=U01DEV", asSlack, http.StatusOK, no},
+	} {
+		code, body := doReq(t, e, http.MethodPost, c.path, "", c.h)
+		if code != c.code || (c.body != "" && strings.TrimSpace(body) != c.body) {
+			t.Errorf("%s: %d %s, want %d %s", c.name, code, body, c.code, c.body)
+		}
+	}
+	// The page still asks: the message is only another way to the same question.
+	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
+		t.Errorf("the page after the message: %d %s", code, body)
+	}
+}
+
+func TestTheSlackAppIsToldNothing(t *testing.T) {
+	fine := closedUnmerged()
+	fine.Phase = "Done"
+	for _, c := range []struct {
+		name, serves, dataClass string
+		facts                   envelope.TaskFacts
+	}{
+		{"of a private task", "acme/web", "internal", closedUnmerged()},
+		{"of a repository it does not serve", "acme/other", "public", closedUnmerged()},
+		{"of a task that went well", "acme/web", "public", fine},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			st := newFakeAdvice()
+			e := slackAdvice(t, st, c.dataClass, c.facts)
+			e.srv.SponsoredRepositories["system:slack-app"] = map[string]bool{c.serves: true}
+			code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice/dm?user=U01DEV", "", asSlack)
+			if code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
+				t.Errorf("%d %s", code, body)
+			}
+			if len(st.dms) != 0 {
+				t.Errorf("it used the day's message: %+v", st.dms)
+			}
+		})
+	}
+}
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -31,6 +31,7 @@ type fakeAdvice struct {
 	answers map[string]fakeAdviceRow     // key: principal|room
 	tips    map[string]store.Tip         // key: principal|repo|entry
 	prefs   map[string]store.AdvicePrefs // key: principal
+	dms     map[string]time.Time         // key: principal
 	fixes   map[string]store.AdviceFix   // key: repo|fixId
 	counted store.PainCounts             // what PainWindowCounts answers
 	windows []store.PainWindow           // what it was asked
@@ -41,6 +42,7 @@ func newFakeAdvice() *fakeAdvice {
 		answers: map[string]fakeAdviceRow{},
 		tips:    map[string]store.Tip{},
 		prefs:   map[string]store.AdvicePrefs{},
+		dms:     map[string]time.Time{},
 		fixes:   map[string]store.AdviceFix{},
 	}
 }
@@ -330,6 +332,18 @@ func (f *fakeAdvice) MarkTipsSeen(_ context.Context, principal string) error {
 	return nil
 }
 
+func (f *fakeAdvice) ClaimAdviceDM(_ context.Context, principal, room string, now time.Time) (bool, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	_, asked := f.answers[principal+"|"+room]
+	prefs, set := f.prefs[principal]
+	if last := f.dms[principal]; asked || (set && !prefs.Ask) || now.Sub(last) < store.DMEvery {
+		return false, nil
+	}
+	f.dms[principal], f.answers[principal+"|"+room] = now, fakeAdviceRow{}
+	return true, nil
+}
+
 func (f *fakeAdvice) AdvicePrefs(_ context.Context, principal string) (store.AdvicePrefs, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
--- /dev/null
+++ b/internal/store/advice_dm_test.go
@@ -0,0 +1,98 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package store
+
+import (
+	"sync"
+	"sync/atomic"
+	"testing"
+	"time"
+)
+
+func TestOneQuestionByMessageADay(t *testing.T) {
+	ctx := t.Context()
+	s, _, _, _ := open(t)
+	start := time.Now().UTC().Truncate(time.Second)
+	claim := func(principal, room string, after time.Duration) bool {
+		t.Helper()
+		got, err := s.ClaimAdviceDM(ctx, principal, room, start.Add(after))
+		if err != nil {
+			t.Fatal(err)
+		}
+		return got
+	}
+	for _, c := range []struct {
+		name, principal, room string
+		after                 time.Duration
+		want                  bool
+	}{
+		{"the first task that went badly", "human:alice", "aaaaaaaa", 0, true},
+		{"the same task, delivered twice", "human:alice", "aaaaaaaa", time.Minute, false},
+		{"a second task the same day", "human:alice", "bbbbbbbb", 23 * time.Hour, false},
+		{"somebody else, the same day", "human:bob", "aaaaaaaa", time.Hour, true},
+		{"another task the next day", "human:alice", "cccccccc", 24 * time.Hour, true},
+		{"a task already asked about, days later", "human:alice", "aaaaaaaa", 72 * time.Hour, false},
+	} {
+		if got := claim(c.principal, c.room, c.after); got != c.want {
+			t.Errorf("%s: claimed %v, want %v", c.name, got, c.want)
+		}
+	}
+	if _, asked, err := s.AdviceAnswer(ctx, "human:alice", "bbbbbbbb"); err != nil || asked {
+		t.Errorf("a refused message counts as asked: %v %v", asked, err)
+	}
+	if _, asked, err := s.AdviceAnswer(ctx, "human:alice", "cccccccc"); err != nil || !asked {
+		t.Errorf("a claimed message does not count as asked: %v %v", asked, err)
+	}
+	// A task whose question they met on its page brings no message, and leaves the day free.
+	if _, err := s.AskAdvice(ctx, "human:carol", "aaaaaaaa"); err != nil {
+		t.Fatal(err)
+	}
+	if claim("human:carol", "aaaaaaaa", 0) || !claim("human:carol", "bbbbbbbb", time.Minute) {
+		t.Error("a question met on the page used the day's message")
+	}
+}
+
+func TestTasksThatEndTogetherBringOneMessage(t *testing.T) {
+	s, _, _, _ := open(t)
+	now := time.Now()
+	var sent atomic.Int32
+	var wg sync.WaitGroup
+	for _, room := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd", "eeeeeeee", "ffffffff"} {
+		wg.Go(func() {
+			got, err := s.ClaimAdviceDM(t.Context(), "human:alice", room, now)
+			if err != nil {
+				t.Error(err)
+			}
+			if got {
+				sent.Add(1)
+			}
+		})
+	}
+	wg.Wait()
+	if sent.Load() != 1 {
+		t.Fatalf("%d messages, want 1", sent.Load())
+	}
+}
+
+func TestTheMessageFollowsThePersonsSwitches(t *testing.T) {
+	ctx := t.Context()
+	s, _, _, _ := open(t)
+	for _, c := range []struct {
+		name, principal string
+		prefs           AdvicePrefs
+		want            bool
+	}{
+		{"the question is off", "human:alice", AdvicePrefs{Start: true}, false},
+		{"only the tip at a start is off", "human:bob", AdvicePrefs{Ask: true}, true},
+	} {
+		if err := s.SetAdvicePrefs(ctx, c.principal, c.prefs); err != nil {
+			t.Fatal(err)
+		}
+		if got, err := s.ClaimAdviceDM(ctx, c.principal, "aaaaaaaa", time.Now()); err != nil || got != c.want {
+			t.Errorf("%s: claimed %v, %v; want %v", c.name, got, err, c.want)
+		}
+		if got, err := s.AdvicePrefs(ctx, c.principal); err != nil || got != c.prefs {
+			t.Errorf("%s: the claim changed the switches to %+v (%v)", c.name, got, err)
+		}
+	}
+}
--- a/internal/store/migrations/embed_test.go
+++ b/internal/store/migrations/embed_test.go
@@ -65,12 +65,13 @@ func TestEmbeddedMigrationCatalog(t *testing.T) {
 		"20261228215702_advice_fine.sql",
 		"20261229073000_advice_readiness.sql",
 		"20261229080000_advice_fixes.sql",
+		"20261229120000_advice_dm.sql",
 	}
 	if !slices.Equal(names, wantNames) {
 		t.Fatalf("files = %q, want %q", names, wantNames)
 	}
-	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20261229080000" {
-		t.Fatalf("versions = %q, want sorted 20260927120000 through 20261229080000", versions)
+	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20261229120000" {
+		t.Fatalf("versions = %q, want sorted 20260927120000 through 20261229120000", versions)
 	}
 	// The txmode-none files are the ones with CREATE INDEX CONCURRENTLY; a change here changes how
 	// they are applied.
````

- [ ] **Step 2: Run them, and see them fail**

```bash
atlas migrate validate --dir file://internal/store/migrations && go vet ./... && go test -count=1 ./internal/store/... ./internal/humanapi
```

Expected: the build fails with `s.ClaimAdviceDM undefined` and `undefined: store.DMEvery`, and `TestEmbeddedMigrationCatalog` misses `20261229120000_advice_dm.sql`.

- [ ] **Step 3: The migration**

If a later migration has merged since, give this one a later date, and then run `atlas migrate hash --dir file://internal/store/migrations`.

````diff
--- /dev/null
+++ b/internal/store/migrations/20261229120000_advice_dm.sql
@@ -0,0 +1,3 @@
+-- Recommendations, stage 3: when a person last got the question as a private message, so that they get at
+-- most one a day. NULL until the first one.
+ALTER TABLE advice_prefs ADD COLUMN dm_at timestamptz;
--- a/internal/store/migrations/atlas.sum
+++ b/internal/store/migrations/atlas.sum
@@ -1,4 +1,4 @@
-h1:ktM//U8gYr01QUAsmjT52IJx8lf+l9FKLdTGG+HOssM=
+h1:ltF4ZH1ert2lmdTsORyQHqbKO818JCt26mRxv6HyMYM=
 20260927120000_rooms.sql h1:2iHh9ofAjF9QEjy2L4Nk4qPz6GPfyTyceOP/Lg2nitE=
 20260929120000_verdicts.sql h1:aat8qDZyfEMLP7P/FyvK90fwdXTcVbUIJte49wiEWNg=
 20261001120000_driver_queue.sql h1:nT+Seb7xn/lYr9A+WtDkWtuGeuR/5Qw7YvrF5ueKQ+k=
@@ -46,3 +46,4 @@ h1:ktM//U8gYr01QUAsmjT52IJx8lf+l9FKLdTGG+HOssM=
 20261228215702_advice_fine.sql h1:MxkdTmqmmm/KjXGjMTMb+Y4XhPG+dOEz+bu9dERXdIA=
 20261229073000_advice_readiness.sql h1:M5Pw2G4pzDkbLV92JkdafLI918uA8AyhUbDBhuSMWOA=
 20261229080000_advice_fixes.sql h1:VQct01+GwDd8egAQ8rWCqi9BWe/wmo4D4A6GGdzEtXg=
+20261229120000_advice_dm.sql h1:xuJZlr6qMXdyi0etlUjB/gas4N8A8b8Cav62iQ1u8wg=
--- a/internal/store/migrations/kustomization.yaml
+++ b/internal/store/migrations/kustomization.yaml
@@ -53,6 +53,7 @@ configMapGenerator:
       - ./20261228215702_advice_fine.sql
       - ./20261229073000_advice_readiness.sql
       - ./20261229080000_advice_fixes.sql
+      - ./20261229120000_advice_dm.sql
       - atlas.sum
     options:
       disableNameSuffixHash: true
````

- [ ] **Step 4: The claim**

````diff
--- a/internal/store/advice.go
+++ b/internal/store/advice.go
@@ -107,6 +107,27 @@ func (s *Store) AskAdvice(ctx context.Context, principal, room string) (bool, er
 	return tag.RowsAffected() == 1, nil
 }
 
+// DMEvery is how long a person goes without a second question by private message.
+const DMEvery = 24 * time.Hour
+
+// ClaimAdviceDM records that principal is asked about room by private message now. False, and nothing is
+// recorded, when they turned the question off, were already asked about this task, or got a message less
+// than DMEvery ago. One statement: of two tasks that end together, one gets the day.
+func (s *Store) ClaimAdviceDM(ctx context.Context, principal, room string, now time.Time) (bool, error) {
+	tag, err := s.pool.Exec(ctx, `WITH day AS (
+			INSERT INTO advice_prefs (principal, dm_at)
+			SELECT $1, $3::timestamptz WHERE NOT EXISTS (SELECT 1 FROM advice_answers WHERE room_id = $2 AND principal = $1)
+			ON CONFLICT (principal) DO UPDATE SET dm_at = EXCLUDED.dm_at
+			WHERE advice_prefs.ask AND (advice_prefs.dm_at IS NULL OR advice_prefs.dm_at <= $4)
+			RETURNING principal)
+		INSERT INTO advice_answers (room_id, principal) SELECT $2, principal FROM day ON CONFLICT DO NOTHING`,
+		principal, room, now.UTC(), now.UTC().Add(-DMEvery))
+	if err != nil {
+		return false, fmt.Errorf("store: claim advice message: %w", err)
+	}
+	return tag.RowsAffected() == 1, nil
+}
+
 // AdviceAnswer is principal's own answer about room. False when they were never asked.
 func (s *Store) AdviceAnswer(ctx context.Context, principal, room string) (a AdviceAnswer, asked bool, err error) {
 	err = s.pool.QueryRow(ctx, `SELECT answer, entry FROM advice_answers WHERE room_id = $1 AND principal = $2`, room, principal).Scan(&a.Answer, &a.Entry)
````

- [ ] **Step 5: The route**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -24,6 +24,7 @@ import (
 // *store.Store implements it.
 type AdviceStore interface {
 	AskAdvice(ctx context.Context, principal, room string) (bool, error)
+	ClaimAdviceDM(ctx context.Context, principal, room string, now time.Time) (bool, error)
 	AdviceAnswer(ctx context.Context, principal, room string) (store.AdviceAnswer, bool, error)
 	AnswerAdvice(ctx context.Context, principal, room, answer string) error
 	RecordAdviceRepository(ctx context.Context, principal, room, repository string) error
@@ -282,6 +283,45 @@ func (s *Server) tipView(t store.Tip) *adviceTip {
 		Room: t.RoomID, State: t.State, Kept: t.Kept, New: t.State == "open" && !t.Seen, At: t.UpdatedAt}
 }
 
+// chatShows reports whether a chat app may show room to the person it acts for: it serves the repository,
+// and Lock 3 lets it name a private one.
+func (s *Server) chatShows(cfg *ProviderConfig, sponsoredID string, room *v1alpha1.Room) bool {
+	return s.sponsoredRepoAllowed(sponsoredID, room.Spec.Repository) && (room.Spec.DataClass == "public" || cfg.AllowPrivateRepos)
+}
+
+// adviceDM serves POST /api/rooms/{id}/advice/dm?user=<chat user>: whether the chat app sends the person this
+// task's question as a private message now. Yes at most once a day for a person and once for a task, and not
+// when they already met the question on the task's page.
+func (s *Server) adviceDM(w http.ResponseWriter, r *http.Request) {
+	p, chatCfg, sponsoredID, ok := s.adviceActor(w, r)
+	if !ok {
+		return
+	}
+	if chatCfg == nil {
+		http.Error(w, "not permitted", http.StatusForbidden)
+		return
+	}
+	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
+	defer cancel()
+	room, t, mine, err := s.judged(ctx, r.PathValue("id"), p)
+	if err != nil {
+		http.Error(w, err.Error(), roomStatus(err))
+		return
+	}
+	var out roomAdvice
+	if mine && advice.Judge(t) == advice.Ask && s.chatShows(chatCfg, sponsoredID, room) {
+		if out.Ask, err = s.Advice.ClaimAdviceDM(ctx, p.ID, room.Name, s.now()); err != nil {
+			s.adviceDown(w, r, err)
+			return
+		}
+	}
+	if out.Ask {
+		out.Why = advice.Why(t)
+		s.Metrics.AdviceAsked(ctx)
+	}
+	writeJSON(w, out)
+}
+
 // roomAdviceRoute serves GET and POST /api/rooms/{id}/advice.
 func (s *Server) roomAdviceRoute(w http.ResponseWriter, r *http.Request) {
 	p, chatCfg, sponsoredID, ok := s.adviceActor(w, r)
@@ -295,16 +335,13 @@ func (s *Server) roomAdviceRoute(w http.ResponseWriter, r *http.Request) {
 		http.Error(w, err.Error(), roomStatus(err))
 		return
 	}
-	if chatCfg != nil {
-		// Enforce repository scope and private-repo Lock 3 for delegated chat callers.
-		if !s.sponsoredRepoAllowed(sponsoredID, room.Spec.Repository) || (room.Spec.DataClass != "public" && !chatCfg.AllowPrivateRepos) {
-			if r.Method == http.MethodPost {
-				http.Error(w, "not permitted", http.StatusForbidden)
-				return
-			}
-			writeJSON(w, roomAdvice{})
+	if chatCfg != nil && !s.chatShows(chatCfg, sponsoredID, room) {
+		if r.Method == http.MethodPost {
+			http.Error(w, "not permitted", http.StatusForbidden)
 			return
 		}
+		writeJSON(w, roomAdvice{})
+		return
 	}
 	if r.Method == http.MethodPost {
 		var in struct {
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -430,6 +430,7 @@ func (s *Server) Routes() http.Handler {
 	if s.Advice != nil {
 		mux.HandleFunc("GET /api/rooms/{id}/advice", s.roomAdviceRoute)
 		mux.HandleFunc("POST /api/rooms/{id}/advice", s.roomAdviceRoute)
+		mux.HandleFunc("POST /api/rooms/{id}/advice/dm", s.adviceDM)
 		mux.HandleFunc("GET /api/advice", s.adviceList)
 		mux.HandleFunc("GET /api/advice/digest", s.adviceDigest)
 		mux.HandleFunc("POST /api/advice/tips", s.adviceAct)
````

- [ ] **Step 6: Run the tests again**

```bash
atlas migrate validate --dir file://internal/store/migrations && go vet ./... && go test -count=1 ./internal/store/... ./internal/humanapi
```

Expected: every test passes.

- [ ] **Step 7: Commit**

```bash
git add internal/humanapi internal/store
git commit -m "feat(advice): at most one private question a day for each person"
```

## Task 2: Each switch changes alone

**Stop asking** must not turn the other switch back on.

**Files:**
- Modify: `internal/humanapi/advice.go`
- Test: `internal/humanapi/advice_dm_test.go`
- Test: `internal/humanapi/advice_test.go`
- Modify: `internal/store/advice.go`
- Test: `internal/store/advice_dm_test.go`
- Test: `internal/store/advice_test.go`

**Interfaces:**
- Consumes: nothing from an earlier task
- Produces: `(*Store).SetAdvicePrefs(ctx, principal string, ask, start *bool) error`; `PUT /api/advice/switches {"ask"?, "start"?}`, also with `?user=`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/advice_dm_test.go
+++ b/internal/humanapi/advice_dm_test.go
@@ -11,6 +11,7 @@ import (
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/store"
 )
 
 // asSlack is the Slack App's own token.
@@ -94,3 +95,33 @@ func TestTheSlackAppIsToldNothing(t *testing.T) {
 		})
 	}
 }
+
+func TestASwitchChangesAlone(t *testing.T) {
+	const path = "/api/advice/switches"
+	st := newFakeAdvice()
+	e := slackAdvice(t, st, "public", closedUnmerged())
+	for _, c := range []struct {
+		name, path, body string
+		h                http.Header
+		code             int
+		want             store.AdvicePrefs // dev1's, afterwards
+	}{
+		{"Stop asking, in Slack", path + "?user=U01DEV", `{"ask":false}`, asSlack, http.StatusNoContent, store.AdvicePrefs{Start: true}},
+		{"the Slack App for nobody", path, `{"ask":true}`, asSlack, http.StatusForbidden, store.AdvicePrefs{Start: true}},
+		{"for somebody not linked", path + "?user=U09NEW", `{"ask":true}`, asSlack, http.StatusForbidden, store.AdvicePrefs{Start: true}},
+		{"on the web, both", path, `{"ask":true,"start":false}`, header("dev1"), http.StatusNoContent, store.AdvicePrefs{Ask: true}},
+		{"neither", path, `{}`, header("dev1"), http.StatusBadRequest, store.AdvicePrefs{Ask: true}},
+	} {
+		if code, body := doReq(t, e, http.MethodPut, c.path, c.body, c.h); code != c.code {
+			t.Errorf("%s: %d %s, want %d", c.name, code, body, c.code)
+		}
+		if got, _ := st.AdvicePrefs(t.Context(), "human:dev1"); got != c.want {
+			t.Errorf("%s: dev1's switches are %+v, want %+v", c.name, got, c.want)
+		}
+	}
+	// Once it is off, no message goes out.
+	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", new(false), nil)
+	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice/dm?user=U01DEV", "", asSlack); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
+		t.Errorf("a message after Stop asking: %d %s", code, body)
+	}
+}
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -354,9 +354,16 @@ func (f *fakeAdvice) AdvicePrefs(_ context.Context, principal string) (store.Adv
 	return p, nil
 }
 
-func (f *fakeAdvice) SetAdvicePrefs(_ context.Context, principal string, p store.AdvicePrefs) error {
+func (f *fakeAdvice) SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error {
+	p, _ := f.AdvicePrefs(ctx, principal)
 	f.mu.Lock()
 	defer f.mu.Unlock()
+	if ask != nil {
+		p.Ask = *ask
+	}
+	if start != nil {
+		p.Start = *start
+	}
 	f.prefs[principal] = p
 	return nil
 }
@@ -588,9 +595,9 @@ func TestThePageShowsTheTipBeforeAPlan(t *testing.T) {
 		}
 	}
 	due(true)
-	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", store.AdvicePrefs{Ask: true})
+	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", nil, new(false))
 	due(false)
-	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", store.AdvicePrefs{Ask: true, Start: true})
+	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", nil, new(true))
 	if code, body := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"shown"}`, header("dev1")); code != http.StatusNoContent {
 		t.Fatalf("shown: %d %s", code, body)
 	}
--- a/internal/store/advice_dm_test.go
+++ b/internal/store/advice_dm_test.go
@@ -85,7 +85,7 @@ func TestTheMessageFollowsThePersonsSwitches(t *testing.T) {
 		{"the question is off", "human:alice", AdvicePrefs{Start: true}, false},
 		{"only the tip at a start is off", "human:bob", AdvicePrefs{Ask: true}, true},
 	} {
-		if err := s.SetAdvicePrefs(ctx, c.principal, c.prefs); err != nil {
+		if err := s.SetAdvicePrefs(ctx, c.principal, &c.prefs.Ask, &c.prefs.Start); err != nil {
 			t.Fatal(err)
 		}
 		if got, err := s.ClaimAdviceDM(ctx, c.principal, "aaaaaaaa", time.Now()); err != nil || got != c.want {
--- a/internal/store/advice_test.go
+++ b/internal/store/advice_test.go
@@ -208,10 +208,21 @@ func TestSwitchesAreOnUntilTurnedOff(t *testing.T) {
 	if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || !got.Ask || !got.Start {
 		t.Fatalf("with no row: %+v %v", got, err)
 	}
-	if err := s.SetAdvicePrefs(ctx, "human:alice", AdvicePrefs{Ask: false, Start: true}); err != nil {
-		t.Fatal(err)
-	}
-	if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || got.Ask || !got.Start {
-		t.Fatalf("ask off: %+v %v", got, err)
+	for _, c := range []struct {
+		name       string
+		ask, start *bool
+		want       AdvicePrefs
+	}{
+		{"the question off", new(false), nil, AdvicePrefs{Start: true}},
+		{"then the tip at a start too", nil, new(false), AdvicePrefs{}},
+		{"the question on again", new(true), nil, AdvicePrefs{Ask: true}},
+		{"both on", new(true), new(true), AdvicePrefs{Ask: true, Start: true}},
+	} {
+		if err := s.SetAdvicePrefs(ctx, "human:alice", c.ask, c.start); err != nil {
+			t.Fatal(err)
+		}
+		if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || got != c.want {
+			t.Fatalf("%s: %+v %v, want %+v", c.name, got, err, c.want)
+		}
 	}
 }
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./... && go test -count=1 ./internal/store ./internal/humanapi
```

Expected: the build fails with `too many arguments in call to s.SetAdvicePrefs`.

- [ ] **Step 3: Write the code**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -33,7 +33,7 @@ type AdviceStore interface {
 	ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error)
 	MarkTipsSeen(ctx context.Context, principal string) error
 	AdvicePrefs(ctx context.Context, principal string) (store.AdvicePrefs, error)
-	SetAdvicePrefs(ctx context.Context, principal string, p store.AdvicePrefs) error
+	SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error
 	AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error)
 	RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error)
 	AdviceFixes(ctx context.Context, repositories []string) ([]store.AdviceFix, error)
@@ -84,7 +84,7 @@ func (s *Server) adviceCaller(w http.ResponseWriter, r *http.Request) (authn.Pri
 	return p, true
 }
 
-// adviceActor resolves the person for room advice and tip actions: either a signed-in human calling
+// adviceActor resolves the person for room advice, tip actions and the switches: either a signed-in human calling
 // directly, or a configured chat provider's sponsored principal acting for a linked, active chat
 // user passed as ?user=<chatUser>. Arbitrary sponsored callers (or unlinked/inactive chat users)
 // are refused with 403.
@@ -570,20 +570,25 @@ func (s *Server) adviceSeen(w http.ResponseWriter, r *http.Request) {
 	w.WriteHeader(http.StatusNoContent)
 }
 
-// adviceSwitches serves PUT /api/advice/switches.
+// adviceSwitches serves PUT /api/advice/switches {"ask"?, "start"?}: one left out stays as it is. A chat app
+// turns the question off this way for the person who pressed Stop asking.
 func (s *Server) adviceSwitches(w http.ResponseWriter, r *http.Request) {
-	p, ok := s.adviceCaller(w, r)
+	p, _, _, ok := s.adviceActor(w, r)
 	if !ok {
 		return
 	}
 	var in struct {
-		Ask   bool `json:"ask"`
-		Start bool `json:"start"`
+		Ask   *bool `json:"ask"`
+		Start *bool `json:"start"`
 	}
 	if !adviceBody(w, r, &in) {
 		return
 	}
-	if err := s.Advice.SetAdvicePrefs(r.Context(), p.ID, store.AdvicePrefs{Ask: in.Ask, Start: in.Start}); err != nil {
+	if in.Ask == nil && in.Start == nil {
+		http.Error(w, "ask or start is true or false", http.StatusBadRequest)
+		return
+	}
+	if err := s.Advice.SetAdvicePrefs(r.Context(), p.ID, in.Ask, in.Start); err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
--- a/internal/store/advice.go
+++ b/internal/store/advice.go
@@ -250,10 +250,10 @@ func (s *Store) AdvicePrefs(ctx context.Context, principal string) (AdvicePrefs,
 	return p, nil
 }
 
-// SetAdvicePrefs records principal's switches.
-func (s *Store) SetAdvicePrefs(ctx context.Context, principal string, p AdvicePrefs) error {
-	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_prefs (principal, ask, at_start) VALUES ($1, $2, $3)
-		ON CONFLICT (principal) DO UPDATE SET ask = EXCLUDED.ask, at_start = EXCLUDED.at_start`, principal, p.Ask, p.Start); err != nil {
+// SetAdvicePrefs turns principal's switches on or off; a nil one stays as it is.
+func (s *Store) SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error {
+	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_prefs (principal, ask, at_start) VALUES ($1, COALESCE($2::boolean, true), COALESCE($3::boolean, true))
+		ON CONFLICT (principal) DO UPDATE SET ask = COALESCE($2, advice_prefs.ask), at_start = COALESCE($3, advice_prefs.at_start)`, principal, ask, start); err != nil {
 		return fmt.Errorf("store: set advice switches: %w", err)
 	}
 	return nil
````

- [ ] **Step 4: Run the tests again**

```bash
go vet ./... && go test -count=1 ./internal/store ./internal/humanapi
```

Expected: every test passes.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi internal/store
git commit -m "feat(advice): each recommendation switch changes alone"
```

## Task 3: The question in Slack

**Files:**
- Modify: `internal/chat/advice.go`
- Test: `internal/chat/advice_test.go`
- Modify: `internal/chat/slack/advice.go`
- Test: `internal/chat/slack/advice_test.go`
- Modify: `internal/chat/slack/app.go`
- Test: `internal/chat/slack/app_test.go`

**Interfaces:**
- Consumes: the two routes of Tasks 1 and 2
- Produces: `Broker.ClaimAdviceDM(ctx, room, user) (RoomAdvice, error)`, `Broker.StopAdvice(ctx, user) error`; `Broker.RoomAdvice` goes

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/chat/advice_test.go
+++ b/internal/chat/advice_test.go
@@ -4,26 +4,66 @@ package chat
 
 import (
 	"encoding/json"
+	"io"
 	"net/http"
 	"net/http/httptest"
+	"slices"
 	"testing"
 )
 
+func TestTheMessageOfTheDay(t *testing.T) {
+	var puts []string
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		user := r.URL.Query().Get("user")
+		switch r.Method + " " + r.URL.Path {
+		case "POST /api/rooms/aaaaaaaa/advice/dm":
+			switch user {
+			case "U01DEV":
+				_, _ = w.Write([]byte(`{"ask":true,"why":"closed"}`))
+			case "U02HAD":
+				_, _ = w.Write([]byte(`{"ask":false}`))
+			case "U03DOWN":
+				http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
+			case "U04OFF":
+				http.NotFound(w, r)
+			default:
+				http.Error(w, "not permitted", http.StatusForbidden)
+			}
+		case "PUT /api/advice/switches":
+			body, _ := io.ReadAll(r.Body)
+			puts = append(puts, user+" "+string(body))
+			w.WriteHeader(http.StatusNoContent)
+		default:
+			http.NotFound(w, r)
+		}
+	}))
+	defer srv.Close()
+	b := Broker{URL: srv.URL, Tokens: staticTokens("tok-1"), HC: srv.Client()}
+	for _, c := range []struct {
+		name, user string
+		want       RoomAdvice
+		fails      bool
+	}{
+		{"it is theirs", "U01DEV", RoomAdvice{Ask: true, Why: "closed"}, false},
+		{"they had one", "U02HAD", RoomAdvice{}, false},
+		{"recommendations are off", "U04OFF", RoomAdvice{}, false},
+		{"the user is not linked", "U05NEW", RoomAdvice{}, false},
+		{"the broker is down", "U03DOWN", RoomAdvice{}, true},
+	} {
+		if got, err := b.ClaimAdviceDM(t.Context(), "aaaaaaaa", c.user); got != c.want || (err != nil) != c.fails {
+			t.Errorf("%s: %+v %v", c.name, got, err)
+		}
+	}
+	if err := b.StopAdvice(t.Context(), "U01DEV"); err != nil || !slices.Equal(puts, []string{`U01DEV {"ask":false}`}) {
+		t.Errorf("Stop asking: %v, sent %q", err, puts)
+	}
+}
+
 func TestBrokerAdviceMethods(t *testing.T) {
 	var gotAuth string
 	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
 		gotAuth = r.Header.Get("Authorization")
 		switch {
-		case r.Method == http.MethodGet && r.URL.Path == "/api/rooms/aaaaaaaa/advice":
-			if r.URL.Query().Get("user") == "U_DISABLED" {
-				http.NotFound(w, r)
-				return
-			}
-			if r.URL.Query().Get("user") != "U01DEV" {
-				http.Error(w, "not permitted", http.StatusForbidden)
-				return
-			}
-			_, _ = w.Write([]byte(`{"ask":true,"why":"closed"}`))
 		case r.Method == http.MethodPost && r.URL.Path == "/api/rooms/aaaaaaaa/advice":
 			var body struct {
 				Answer string `json:"answer"`
@@ -54,28 +94,14 @@ func TestBrokerAdviceMethods(t *testing.T) {
 
 	b := Broker{URL: srv.URL, Tokens: staticTokens("tok-1"), HC: srv.Client()}
 
-	// GET room advice
-	adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U01DEV")
-	if err != nil || !adv.Ask || adv.Why != "closed" {
-		t.Fatalf("RoomAdvice: %+v, err=%v", adv, err)
-	}
-	if gotAuth != "Bearer tok-1" {
-		t.Fatalf("auth = %q", gotAuth)
-	}
-
-	// 404 (disabled) and 403 (unlinked) return ask=false with nil error.
-	if adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U_DISABLED"); err != nil || adv.Ask {
-		t.Fatalf("disabled RoomAdvice: %+v, err=%v", adv, err)
-	}
-	if adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U_OTHER"); err != nil || adv.Ask {
-		t.Fatalf("forbidden RoomAdvice: %+v, err=%v", adv, err)
-	}
-
 	// POST answer
 	answered, err := b.AnswerRoomAdvice(t.Context(), "aaaaaaaa", "U01DEV", "off_course")
 	if err != nil || answered.Tip == nil || answered.Tip.Entry != "scope" {
 		t.Fatalf("AnswerRoomAdvice: %+v, err=%v", answered, err)
 	}
+	if gotAuth != "Bearer tok-1" {
+		t.Fatalf("auth = %q", gotAuth)
+	}
 
 	// POST tip action
 	if err := b.ActOnAdviceTip(t.Context(), "U01DEV", AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "kept", Room: "aaaaaaaa"}); err != nil {
--- a/internal/chat/slack/advice_test.go
+++ b/internal/chat/slack/advice_test.go
@@ -4,9 +4,14 @@ package slack
 
 import (
 	"encoding/json"
+	"errors"
+	"maps"
 	"net/http"
 	"net/http/httptest"
 	"net/url"
+	"os"
+	"regexp"
+	"slices"
 	"strings"
 	"testing"
 
@@ -14,21 +19,16 @@ import (
 	"github.com/Smana/maku/internal/webhook"
 )
 
-func pressDMButton(t *testing.T, rig *appRig, dmChannel, user, msgTS, actionID, value, actionTS string) int {
+// pressDM is user's press on a button of the message msgTS, in their own DM with the App.
+func pressDM(t *testing.T, rig *appRig, channel, user, actionID, value, actionTS string) {
 	t.Helper()
 	payload, err := json.Marshal(map[string]any{
-		"type":    "block_actions",
-		"team":    map[string]string{"id": rig.app.TeamID},
-		"user":    map[string]string{"id": user},
-		"channel": map[string]string{"id": dmChannel},
-		"container": map[string]string{
-			"message_ts": msgTS,
-		},
-		"actions": []map[string]string{{
-			"action_id": actionID,
-			"value":     value,
-			"action_ts": actionTS,
-		}},
+		"type":      "block_actions",
+		"team":      map[string]string{"id": rig.app.TeamID},
+		"user":      map[string]string{"id": user},
+		"channel":   map[string]string{"id": channel},
+		"container": map[string]string{"message_ts": "1729.1000"},
+		"actions":   []map[string]string{{"action_id": actionID, "value": value, "action_ts": actionTS}},
 	})
 	if err != nil {
 		t.Fatal(err)
@@ -38,169 +38,212 @@ func pressDMButton(t *testing.T, rig *appRig, dmChannel, user, msgTS, actionID,
 	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
 	rec := httptest.NewRecorder()
 	rig.app.door().ServeHTTP(rec, req)
-	return rec.Code
+	if rec.Code != http.StatusOK {
+		t.Fatalf("press %s: %d", actionID, rec.Code)
+	}
 }
 
-func TestAdviceDMQuestionOnRoomEndedAndDedup(t *testing.T) {
-	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
-	_ = rig.threads.Put(t.Context(), "aaaaaaaa", Thread{
-		Channel:    "C03",
-		TS:         "1729.0001",
-		Repository: "Smana/maku",
-		Author:     "U02DEF",
-		Filer:      "U09MNT",
-	})
-	rig.broker.roomAdvice = map[string]chat.RoomAdvice{
-		"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"},
+// endedTask is a task that U02DEF started in C03 and U09MNT filed.
+func endedTask(t *testing.T) *appRig {
+	t.Helper()
+	rig := newAppRig(t, Channel{Repositories: []string{"acme/web"}, MaxCostUSD: 2})
+	if err := rig.threads.Put(t.Context(), "aaaaaaaa", Thread{Channel: "C03", TS: "1729.0001", Repository: "acme/web", Author: "U02DEF", Filer: "U09MNT"}); err != nil {
+		t.Fatal(err)
 	}
+	return rig
+}
 
-	// First room.ended webhook posts the thread end line in C03 AND sends a private DM to U02DEF only.
-	out := rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"})
-	if out != "posted" {
+func TestTheQuestionGoesToWhoStartedTheTask(t *testing.T) {
+	rig := endedTask(t)
+	rig.broker.adviceDM = map[string]chat.RoomAdvice{"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"}}
+	if out := rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"}); out != "posted" {
 		t.Fatalf("deliverEvent = %q, want posted", out)
 	}
 	dms := rig.slack.dms("U02DEF")
-	if len(dms) != 1 {
-		t.Fatalf("starter DMs = %d, want 1", len(dms))
+	if len(dms) != 1 || len(rig.slack.dms("U09MNT")) != 0 {
+		t.Fatalf("messages: %+v to who started it, %+v to who filed it", dms, rig.slack.dms("U09MNT"))
+	}
+	if dms[0].thread != "" {
+		t.Errorf("the message is in a thread: %q", dms[0].thread)
 	}
-	if len(rig.slack.dms("U09MNT")) != 0 {
-		t.Fatalf("teammate/filer received DM: %+v", rig.slack.dms("U09MNT"))
+	for _, want := range []string{"*acme/web*: The pull request was closed without merging.", "https://rooms.example/r/aaaaaaaa|Open in Maku", "What went wrong?"} {
+		if !strings.Contains(dms[0].text, want) {
+			t.Errorf("the message does not say %q: %q", want, dms[0].text)
+		}
 	}
-	dm := dms[0]
-	if dm.thread != "" {
-		t.Errorf("DM should not be threaded: %q", dm.thread)
+	var at []int
+	for _, want := range []string{`"text":"Off course"`, `"text":"Not really done"`, `"text":"Hard to review"`, `"text":"Something else"`, `"text":"Nothing"`,
+		`"block_id":"maku_advice_dismiss"`, `"text":"Close"`, `"text":"Stop asking"`} {
+		at = append(at, strings.Index(string(dms[0].blocks), want))
 	}
-	if !strings.Contains(dm.text, "closed without merging") || !strings.Contains(dm.text, "What went wrong?") {
-		t.Errorf("DM text missing why/question: %q", dm.text)
+	if at[0] < 0 || !slices.IsSorted(at) {
+		t.Errorf("a button is missing, or out of order: %v in %s", at, dms[0].blocks)
 	}
-	blocksStr := string(dm.blocks)
-	for _, want := range []string{"Off course", "Not really done", "Hard to review", "Something else", "Nothing was wrong", "Close"} {
-		if !strings.Contains(blocksStr, want) {
-			t.Errorf("DM blocks missing button %q: %s", want, blocksStr)
-		}
+	if !strings.Contains(string(dms[0].blocks), "Maku asks at most once a day. Nobody else sees your answer.") {
+		t.Errorf("the message does not say how often it comes, and who reads the answer: %s", dms[0].blocks)
 	}
-	// Ensure channel post does NOT contain the advice question.
 	for _, p := range rig.posts() {
 		if p.channel == "C03" && strings.Contains(p.text, "What went wrong?") {
-			t.Fatalf("advice question leaked to channel C03: %+v", p)
+			t.Errorf("the channel was asked: %+v", p)
 		}
 	}
-
-	// Duplicate webhook delivery for the same (room, user) must NOT send a second DM.
-	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"})
-	if got := len(rig.slack.dms("U02DEF")); got != 1 {
-		t.Fatalf("duplicate webhook sent %d DMs, want 1", got)
-	}
 }
 
-func TestAdviceDMNotSentWhenAskFalseOrRoutine(t *testing.T) {
-	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
-	_ = rig.threads.Put(t.Context(), "aaaaaaaa", Thread{
-		Channel:    "C03",
-		TS:         "1729.0001",
-		Repository: "Smana/maku",
-		Author:     "U02DEF",
-	})
-	rig.broker.roomAdvice = map[string]chat.RoomAdvice{
-		"aaaaaaaa|U02DEF": {Ask: false},
+func TestATaskStartedOutsideSlackBringsNoMessage(t *testing.T) {
+	rig := endedTask(t)
+	if err := rig.threads.Put(t.Context(), "bbbbbbbb", Thread{Channel: "C03", TS: "1729.0002", Repository: "acme/web"}); err != nil {
+		t.Fatal(err)
 	}
-
-	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Merged"})
-	if len(rig.slack.dms("U02DEF")) != 0 {
-		t.Fatalf("ask=false should send no DM: %+v", rig.slack.dms("U02DEF"))
+	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "bbbbbbbb", State: "Closed"})
+	if len(rig.broker.adviceClaims) != 0 {
+		t.Fatalf("the broker was asked about nobody: %q", rig.broker.adviceClaims)
 	}
+}
 
-	// Even if ask=true in stub, routine webhooks never ask.
-	rig.broker.roomAdvice["aaaaaaaa|U02DEF"] = chat.RoomAdvice{Ask: true, Why: "closed"}
-	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", Source: "routine", State: "Closed"})
-	if len(rig.slack.dms("U02DEF")) != 0 {
-		t.Fatalf("routine should send no DM: %+v", rig.slack.dms("U02DEF"))
+func TestNoQuestionByMessage(t *testing.T) {
+	yes := map[string]chat.RoomAdvice{"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"}}
+	for _, c := range []struct {
+		name  string
+		event webhook.Event
+		says  map[string]chat.RoomAdvice
+		err   error
+		asked int
+	}{
+		{"the broker says no: they had one today, or turned it off", webhook.Event{Type: "room.ended", State: "Closed"}, nil, nil, 1},
+		{"the broker does not answer", webhook.Event{Type: "room.ended", State: "Closed"}, yes, errors.New("down"), 1},
+		{"a routine's task", webhook.Event{Type: "room.ended", State: "Closed", Source: "routine"}, yes, nil, 0},
+		{"a task that goes on", webhook.Event{Type: "room.pr_opened"}, yes, nil, 0},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			rig := endedTask(t)
+			rig.broker.adviceDM, rig.broker.adviceDMErr = c.says, c.err
+			c.event.Room = "aaaaaaaa"
+			_ = rig.app.deliverEvent(t.Context(), c.event)
+			if dms := rig.slack.dms("U02DEF"); len(dms) != 0 {
+				t.Errorf("sent %+v", dms)
+			}
+			if got := len(rig.broker.adviceClaims); got != c.asked {
+				t.Errorf("the broker was asked %d times, want %d", got, c.asked)
+			}
+		})
 	}
 }
 
-func TestAdviceDMButtonFlowAnswerThenKeepOrDismiss(t *testing.T) {
-	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
-	rig.broker.adviceAnswer = chat.RoomAdvice{
-		Ask:    false,
-		Answer: "off_course",
-		Tip: &chat.AdviceTip{
-			Repository: "Smana/maku",
-			Entry:      "scope",
-			Pain:       "off_course",
-			Line:       "Next time, say what to leave alone: a path or a feature.",
-			Room:       "aaaaaaaa",
-		},
+func TestAPressInTheMessage(t *testing.T) {
+	tip := chat.RoomAdvice{Answer: "off_course", Tip: &chat.AdviceTip{Repository: "acme/web", Entry: "scope", Pain: "off_course",
+		Line: "Next time, say what to leave alone: a path or a feature.", Source: "https://docs.example/scope", Room: "aaaaaaaa"}}
+	for _, c := range []struct {
+		name, action, value string
+		answer              chat.RoomAdvice // the broker's
+		says                []string
+		buttons             bool
+		answers             []adviceAnswerCall
+		tips                []adviceTipCall
+		stops               []string
+	}{
+		{name: "an answer that brings a tip", action: actionAdviceOffCourse, value: adviceAnswerValue("aaaaaaaa", "off_course"), answer: tip,
+			says:    []string{"*acme/web*: Next time, say what to leave alone", "<https://docs.example/scope|Source>", "https://rooms.example/r/aaaaaaaa|Open in Maku"},
+			buttons: true, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "off_course"}}},
+		{name: "an answer that brings none", action: actionAdviceOther, value: adviceAnswerValue("aaaaaaaa", "other"),
+			says: []string{"Noted."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "other"}}},
+		{name: "nothing was wrong", action: actionAdviceFine, value: adviceAnswerValue("aaaaaaaa", "fine"),
+			says: []string{"Noted."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "fine"}}},
+		{name: "Close", action: actionAdviceClose, value: adviceAnswerValue("aaaaaaaa", "closed"),
+			says: []string{"Closed."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "closed"}}},
+		{name: "Stop asking", action: actionAdviceStop, value: adviceAnswerValue("aaaaaaaa", "stop"),
+			says: []string{"Maku will not ask you again.", "https://rooms.example/system"}, stops: []string{"U02DEF"}},
+		{name: "keep the tip", action: actionAdviceTipKeep, value: adviceTipValue("kept", "aaaaaaaa", "scope", "acme/web"),
+			says: []string{"It will be in your next request on *acme/web*."},
+			tips: []adviceTipCall{{user: "U02DEF", act: chat.AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "kept", Room: "aaaaaaaa"}}}},
+		{name: "dismiss the tip", action: actionAdviceTipDismiss, value: adviceTipValue("dismissed", "aaaaaaaa", "scope", "acme/web"),
+			says: []string{"Dismissed for 90 days on *acme/web*."},
+			tips: []adviceTipCall{{user: "U02DEF", act: chat.AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "dismissed", Room: "aaaaaaaa"}}}},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			rig := endedTask(t)
+			rig.broker.adviceAnswer = c.answer
+			pressDM(t, rig, "D01DM", "U02DEF", c.action, c.value, "1729.2001")
+			if !slices.Equal(rig.broker.adviceAnswers, c.answers) || !slices.Equal(rig.broker.adviceTips, c.tips) || !slices.Equal(rig.broker.adviceStops, c.stops) {
+				t.Errorf("the broker got answers %+v, tips %+v, stops %+v", rig.broker.adviceAnswers, rig.broker.adviceTips, rig.broker.adviceStops)
+			}
+			updates := rig.slack.updatesMade()
+			if len(updates) != 1 || updates[0].channel != "D01DM" || updates[0].ts != "1729.1000" {
+				t.Fatalf("updates: %+v", updates)
+			}
+			for _, want := range c.says {
+				if !strings.Contains(updates[0].text, want) {
+					t.Errorf("the message does not say %q: %q", want, updates[0].text)
+				}
+			}
+			if got := strings.Contains(string(updates[0].blocks), `"actions"`); got != c.buttons {
+				t.Errorf("buttons left: %v, want %v: %s", got, c.buttons, updates[0].blocks)
+			}
+		})
 	}
+}
 
-	// 1. User clicks "Off course" in DM -> broker receives answer, DM updates in place with tip + Keep/Dismiss buttons.
-	code := pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course"), "1729.2001")
-	if code != http.StatusOK {
-		t.Fatalf("answer click status = %d", code)
-	}
-	if len(rig.broker.adviceAnswers) != 1 || rig.broker.adviceAnswers[0] != (adviceAnswerCall{room: "aaaaaaaa", user: "U02DEF", answer: "off_course"}) {
-		t.Fatalf("broker answers = %+v", rig.broker.adviceAnswers)
-	}
-	updates := rig.slack.updatesMade()
-	if len(updates) != 1 {
-		t.Fatalf("updates = %d, want 1", len(updates))
-	}
-	if !strings.Contains(updates[0].text, "say what to leave alone") {
-		t.Errorf("tip update text = %q", updates[0].text)
-	}
-	if !strings.Contains(string(updates[0].blocks), "Add to my next task") || !strings.Contains(string(updates[0].blocks), "Dismiss") {
-		t.Errorf("tip update missing action buttons: %s", string(updates[0].blocks))
+// As on the web: the message stays as it was, so the person can press again, and says so.
+func TestAPressThatFailsSaysSo(t *testing.T) {
+	down := errors.New("down")
+	for name, press := range map[string][2]string{
+		"an answer":     {actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course")},
+		"Stop asking":   {actionAdviceStop, adviceAnswerValue("aaaaaaaa", "stop")},
+		"an act on tip": {actionAdviceTipKeep, adviceTipValue("kept", "aaaaaaaa", "scope", "acme/web")},
+	} {
+		t.Run(name, func(t *testing.T) {
+			rig := endedTask(t)
+			rig.broker.adviceAnsErr, rig.broker.adviceTipErr, rig.broker.adviceStopErr = down, down, down
+			pressDM(t, rig, "D01DM", "U02DEF", press[0], press[1], "1729.2001")
+			if got := rig.slack.updatesMade(); len(got) != 0 {
+				t.Errorf("the message changed: %+v", got)
+			}
+			want := ephemeral{channel: "D01DM", user: "U02DEF", text: "That was not saved. Try again."}
+			if got := rig.slack.whispers(); !slices.Equal(got, []ephemeral{want}) {
+				t.Errorf("said %+v, want %+v", got, want)
+			}
+		})
 	}
+}
 
-	// 2. User clicks "Add to my next task" -> broker receives ActOnAdviceTip(kept), DM updates cleanly with no buttons.
-	code = pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceTipKeep, adviceTipValue("kept", "aaaaaaaa", "scope", "Smana/maku"), "1729.2002")
-	if code != http.StatusOK {
-		t.Fatalf("keep click status = %d", code)
-	}
-	if len(rig.broker.adviceTips) != 1 || rig.broker.adviceTips[0].act.Act != "kept" || rig.broker.adviceTips[0].act.Entry != "scope" {
-		t.Fatalf("broker tip acts = %+v", rig.broker.adviceTips)
-	}
-	updates = rig.slack.updatesMade()
-	if len(updates) != 2 || !strings.Contains(updates[1].text, "Saved") || strings.Contains(string(updates[1].blocks), `"actions"`) {
-		t.Fatalf("keep update = %+v, blocks=%s", updates[1], string(updates[1].blocks))
+func TestTheButtonsWorkInADMOnly(t *testing.T) {
+	rig := endedTask(t)
+	pressDM(t, rig, "C03", "U02DEF", actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course"), "1729.3001")
+	pressDM(t, rig, "C03", "U02DEF", actionAdviceStop, adviceAnswerValue("aaaaaaaa", "stop"), "1729.3002")
+	if len(rig.broker.adviceAnswers)+len(rig.broker.adviceStops) != 0 {
+		t.Fatal("a press in a channel reached the broker")
 	}
+}
 
-	// 3. User clicks "Dismiss" on another tip -> broker receives ActOnAdviceTip(dismissed), DM updates cleanly.
-	code = pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1001", actionAdviceTipDismiss, adviceTipValue("dismissed", "bbbbbbbb", "split", "Smana/maku"), "1729.2003")
-	if code != http.StatusOK {
-		t.Fatalf("dismiss click status = %d", code)
+// The question is one question: Slack asks it in the web page's words.
+func TestTheMessageUsesTheWebPagesWords(t *testing.T) {
+	src, err := os.ReadFile("../../../web/src/advice.ts")
+	if err != nil {
+		t.Fatal(err)
 	}
-	if len(rig.broker.adviceTips) != 2 || rig.broker.adviceTips[1].act.Act != "dismissed" {
-		t.Fatalf("broker tip acts = %+v", rig.broker.adviceTips)
+	between := func(from, to string) string {
+		_, rest, ok := strings.Cut(string(src), from)
+		block, _, closed := strings.Cut(rest, to)
+		if !ok || !closed {
+			t.Fatalf("web/src/advice.ts has no %q", from)
+		}
+		return block
 	}
-	updates = rig.slack.updatesMade()
-	if len(updates) != 3 || !strings.Contains(updates[2].text, "Dismissed") || strings.Contains(string(updates[2].blocks), `"actions"`) {
-		t.Fatalf("dismiss update = %+v", updates[2])
+	var labels []adviceAnswerButton
+	for _, m := range regexp.MustCompile(`\["(\w+)", "([^"]+)"\]`).FindAllStringSubmatch(between("const ANSWERS", "];"), -1) {
+		labels = append(labels, adviceAnswerButton{answer: m[1], label: m[2]})
 	}
-}
-
-func TestAdviceDMFineClosedAndNonDMRefusal(t *testing.T) {
-	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
-
-	// Fine answer updates DM cleanly with no tip.
-	rig.broker.adviceAnswer = chat.RoomAdvice{Ask: false, Answer: "fine"}
-	pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceFine, adviceAnswerValue("aaaaaaaa", "fine"), "1729.3001")
-	updates := rig.slack.updatesMade()
-	if len(updates) != 1 || !strings.Contains(updates[0].text, "nothing was wrong") || strings.Contains(string(updates[0].blocks), `"actions"`) {
-		t.Fatalf("fine update = %+v", updates)
+	var ours []adviceAnswerButton
+	for _, b := range adviceAnswerButtons[:len(labels)] {
+		ours = append(ours, adviceAnswerButton{answer: b.answer, label: b.label})
 	}
-
-	// Closed answer updates DM cleanly.
-	rig.broker.adviceAnswer = chat.RoomAdvice{Ask: false, Answer: "closed"}
-	pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1001", actionAdviceClose, adviceAnswerValue("bbbbbbbb", "closed"), "1729.3002")
-	updates = rig.slack.updatesMade()
-	if len(updates) != 2 || !strings.Contains(updates[1].text, "Dismissed") || strings.Contains(string(updates[1].blocks), `"actions"`) {
-		t.Fatalf("closed update = %+v", updates)
+	if len(labels) != 5 || !slices.Equal(ours, labels) {
+		t.Errorf("Slack's answers are %v, the page's %v", ours, labels)
 	}
-
-	// Clicking an advice button in a non-DM channel is ignored (zero broker calls).
-	before := len(rig.broker.adviceAnswers)
-	pressDMButton(t, rig, "C03", "U02DEF", "1729.1002", actionAdviceOffCourse, adviceAnswerValue("cccccccc", "off_course"), "1729.3003")
-	if len(rig.broker.adviceAnswers) != before {
-		t.Fatal("advice button in non-DM channel should be ignored")
+	why := map[string]string{}
+	for _, m := range regexp.MustCompile(`(\w+): "([^"]+)"`).FindAllStringSubmatch(between("const WHY: Record<string, string> = {", "};"), -1) {
+		why[m[1]] = m[2]
+	}
+	if !maps.Equal(why, adviceWhy) {
+		t.Errorf("Slack's reasons are %v, the page's %v", adviceWhy, why)
 	}
 }
--- a/internal/chat/slack/app_test.go
+++ b/internal/chat/slack/app_test.go
@@ -349,8 +349,11 @@ type stubBroker struct {
 	verifyHook    func(ctx context.Context)
 	digest        RoutineDigest
 	digestErr     error
-	roomAdvice    map[string]chat.RoomAdvice // key: room|user or room
-	roomAdviceErr error
+	adviceDM      map[string]chat.RoomAdvice // key: room|user
+	adviceDMErr   error
+	adviceClaims  []string // room|user, each ClaimAdviceDM
+	adviceStops   []string // user, each StopAdvice
+	adviceStopErr error
 	adviceAnswers []adviceAnswerCall
 	adviceAnswer  chat.RoomAdvice
 	adviceAnsErr  error
@@ -369,19 +372,18 @@ type adviceTipCall struct {
 	act  chat.AdviceTipAction
 }
 
-func (b *stubBroker) RoomAdvice(_ context.Context, room, user string) (chat.RoomAdvice, error) {
+func (b *stubBroker) ClaimAdviceDM(_ context.Context, room, user string) (chat.RoomAdvice, error) {
 	b.mu.Lock()
 	defer b.mu.Unlock()
-	if b.roomAdviceErr != nil {
-		return chat.RoomAdvice{}, b.roomAdviceErr
-	}
-	if v, ok := b.roomAdvice[room+"|"+user]; ok {
-		return v, nil
-	}
-	if v, ok := b.roomAdvice[room]; ok {
-		return v, nil
-	}
-	return chat.RoomAdvice{}, nil
+	b.adviceClaims = append(b.adviceClaims, room+"|"+user)
+	return b.adviceDM[room+"|"+user], b.adviceDMErr
+}
+
+func (b *stubBroker) StopAdvice(_ context.Context, user string) error {
+	b.mu.Lock()
+	defer b.mu.Unlock()
+	b.adviceStops = append(b.adviceStops, user)
+	return b.adviceStopErr
 }
 
 func (b *stubBroker) AnswerRoomAdvice(_ context.Context, room, user, answer string) (chat.RoomAdvice, error) {
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./... && go test -count=1 ./internal/chat/... ./internal/app/slackapp && hack/slackdeps.sh
```

Expected: the build fails with `b.ClaimAdviceDM undefined`, `undefined: actionAdviceStop` and `undefined: adviceWhy`.

- [ ] **Step 3: The calls**

````diff
--- a/internal/chat/advice.go
+++ b/internal/chat/advice.go
@@ -13,11 +13,17 @@ import (
 )
 
 const (
-	adviceTipsPath   = "/api/advice/tips"
-	adviceDigestPath = "/api/advice/digest"
+	adviceTipsPath     = "/api/advice/tips"
+	adviceSwitchesPath = "/api/advice/switches"
+	adviceDigestPath   = "/api/advice/digest"
 )
 
-// AdviceTip is one recommendation tip returned by GET/POST /api/rooms/{id}/advice.
+func roomAdvicePath(room string) string { return "/api/rooms/" + url.PathEscape(room) + "/advice" }
+
+// actAs is path for the linked person behind the chat user.
+func actAs(path, user string) string { return path + "?" + url.Values{"user": {user}}.Encode() }
+
+// AdviceTip is one thing to try next time.
 type AdviceTip struct {
 	Repository string    `json:"repository"`
 	Entry      string    `json:"entry"`
@@ -34,7 +40,7 @@ type AdviceTip struct {
 	At         time.Time `json:"at"`
 }
 
-// RoomAdvice is GET/POST /api/rooms/{id}/advice's answer for one person.
+// RoomAdvice is what the broker says of one task to one person: ask them, or here is a tip.
 type RoomAdvice struct {
 	Ask    bool       `json:"ask"`
 	Why    string     `json:"why,omitempty"`
@@ -62,44 +68,35 @@ type AdviceDigest struct {
 	FixesSent     int            `json:"fixesSent"`
 }
 
-// RoomAdvice fetches GET /api/rooms/{room}/advice on behalf of the linked chat user.
-// When recommendations are disabled (404) or the user is not permitted/unlinked (403), it returns
-// an empty RoomAdvice (Ask == false) with nil error so callers quietly skip messaging.
-func (b Broker) RoomAdvice(ctx context.Context, room, user string) (RoomAdvice, error) {
-	path := "/api/rooms/" + url.PathEscape(room) + "/advice"
-	if user != "" {
-		path += "?" + url.Values{"user": {user}}.Encode()
-	}
-	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
-	if err != nil {
+// ClaimAdviceDM asks whether user gets room's question as a private message now
+// (POST /api/rooms/{room}/advice/dm). A yes is their one message of the day, so the caller sends it. With
+// recommendations off (404) or a user the broker does not know (403) the answer is no.
+func (b Broker) ClaimAdviceDM(ctx context.Context, room, user string) (RoomAdvice, error) {
+	path := roomAdvicePath(room) + "/dm"
+	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: actAs(path, user)})
+	switch {
+	case err != nil:
 		return RoomAdvice{}, err
-	}
-	if status == http.StatusNotFound || status == http.StatusForbidden {
+	case status == http.StatusNotFound || status == http.StatusForbidden:
 		return RoomAdvice{}, nil
-	}
-	if status != http.StatusOK {
+	case status != http.StatusOK:
 		return RoomAdvice{}, routeError(path, status, raw)
 	}
 	var out RoomAdvice
 	if err := json.Unmarshal(raw, &out); err != nil {
-		return RoomAdvice{}, fmt.Errorf("chat: room advice decode: %w", err)
+		return RoomAdvice{}, fmt.Errorf("chat: advice message decode: %w", err)
 	}
 	return out, nil
 }
 
-// AnswerRoomAdvice posts an answer to POST /api/rooms/{room}/advice on behalf of the linked chat user.
+// AnswerRoomAdvice records user's answer about room, and returns the tip it brings, if any.
 func (b Broker) AnswerRoomAdvice(ctx context.Context, room, user, answer string) (RoomAdvice, error) {
-	path := "/api/rooms/" + url.PathEscape(room) + "/advice"
-	if user != "" {
-		path += "?" + url.Values{"user": {user}}.Encode()
-	}
-	body, err := json.Marshal(struct {
-		Answer string `json:"answer"`
-	}{Answer: answer})
+	body, err := json.Marshal(map[string]string{"answer": answer})
 	if err != nil {
 		return RoomAdvice{}, err
 	}
-	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
+	path := roomAdvicePath(room)
+	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: actAs(path, user), body: body, json: true})
 	if err != nil {
 		return RoomAdvice{}, err
 	}
@@ -113,23 +110,27 @@ func (b Broker) AnswerRoomAdvice(ctx context.Context, room, user, answer string)
 	return out, nil
 }
 
-// ActOnAdviceTip posts a tip action (kept/dismissed/used/shown) to POST /api/advice/tips on behalf
-// of the linked chat user.
+// ActOnAdviceTip records what user did with a tip: kept or dismissed.
 func (b Broker) ActOnAdviceTip(ctx context.Context, user string, act AdviceTipAction) error {
-	path := adviceTipsPath
-	if user != "" {
-		path += "?" + url.Values{"user": {user}}.Encode()
-	}
-	body, err := json.Marshal(act)
+	return b.adviceSend(ctx, http.MethodPost, adviceTipsPath, user, act)
+}
+
+// StopAdvice turns the question off for user, in the chat and on the web.
+func (b Broker) StopAdvice(ctx context.Context, user string) error {
+	return b.adviceSend(ctx, http.MethodPut, adviceSwitchesPath, user, map[string]bool{"ask": false})
+}
+
+func (b Broker) adviceSend(ctx context.Context, method, path, user string, in any) error {
+	body, err := json.Marshal(in)
 	if err != nil {
 		return err
 	}
-	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
+	raw, status, err := b.roundTrip(ctx, request{method: method, path: actAs(path, user), body: body, json: true})
 	if err != nil {
 		return err
 	}
-	if status != http.StatusNoContent && status != http.StatusOK {
-		return routeError(adviceTipsPath, status, raw)
+	if status != http.StatusNoContent {
+		return routeError(path, status, raw)
 	}
 	return nil
 }
````

- [ ] **Step 4: The message and its buttons**

````diff
--- a/internal/chat/slack/advice.go
+++ b/internal/chat/slack/advice.go
@@ -11,8 +11,8 @@ import (
 	"github.com/Smana/maku/internal/chat"
 )
 
-// Action IDs for recommendations Stage 3 DM interactions (adapter-local, never forwarded to
-// /api/chat/*; verified by /api/chat/verify under Events API before dispatch).
+// The action ids of the question sent by private message, and of its tip (adapter-local, never forwarded
+// to /api/chat/*; verified by /api/chat/verify under Events API before dispatch).
 const (
 	actionAdviceOffCourse    = "advice_answer_off_course"
 	actionAdviceNotDone      = "advice_answer_not_done"
@@ -20,23 +20,43 @@ const (
 	actionAdviceOther        = "advice_answer_other"
 	actionAdviceFine         = "advice_answer_fine"
 	actionAdviceClose        = "advice_answer_close"
+	actionAdviceStop         = "advice_stop"
 	actionAdviceTipKeep      = "advice_tip_keep"
 	actionAdviceTipDismiss   = "advice_tip_dismiss"
 )
 
+// adviceStop is Stop asking's value: it turns the question off, and is no answer about the task.
+const adviceStop = "stop"
+
+// adviceNotSaved is what a press that failed says: the web page's words.
+const adviceNotSaved = "That was not saved. Try again."
+
 type adviceAnswerButton struct {
 	actionID string
 	answer   string
 	label    string
 }
 
+// adviceAnswerButtons is the web page's answers (web/src/advice.ts), in its order, then the two that
+// answer nothing.
 var adviceAnswerButtons = []adviceAnswerButton{
 	{actionID: actionAdviceOffCourse, answer: "off_course", label: "Off course"},
 	{actionID: actionAdviceNotDone, answer: "not_done", label: "Not really done"},
 	{actionID: actionAdviceHardToReview, answer: "hard_to_review", label: "Hard to review"},
 	{actionID: actionAdviceOther, answer: "other", label: "Something else"},
-	{actionID: actionAdviceFine, answer: "fine", label: "Nothing was wrong"},
+	{actionID: actionAdviceFine, answer: "fine", label: "Nothing"},
 	{actionID: actionAdviceClose, answer: "closed", label: "Close"},
+	{actionID: actionAdviceStop, answer: adviceStop, label: "Stop asking"},
+}
+
+// adviceWhy is the web page's sentence for each signal behind the question.
+var adviceWhy = map[string]string{
+	"closed":        "The pull request was closed without merging.",
+	"reverted":      "The change was reverted.",
+	"handed_back":   "Maku handed this back unfinished.",
+	"changes_asked": "Someone asked for changes.",
+	"human_commits": "Someone pushed commits to the pull request.",
+	"steered":       "People stepped in during a run.",
 }
 
 func adviceAnswerForAction(actionID string) (string, bool) {
@@ -89,88 +109,43 @@ func parseAdviceTipValue(v string) (act, room, entry, repo string, ok bool) {
 	return act, room, entry, repo, true
 }
 
-func adviceWhyLine(why string) string {
-	switch why {
-	case "closed":
-		return "The pull request was closed without merging."
-	case "reverted":
-		return "The change was reverted."
-	case "handed_back":
-		return "The task was handed back unfinished."
-	case "changes_asked":
-		return "A person asked for changes on the pull request."
-	case "human_commits":
-		return "A person pushed commits before the merge."
-	case "steered":
-		return "People stepped in during the run."
-	default:
-		return "Someone had to redo work on this task."
-	}
+func openInMaku(roomsURL, room string) string {
+	return "<" + strings.TrimSuffix(roomsURL, "/") + "/r/" + room + "|Open in Maku>"
+}
+
+func adviceButton(b adviceAnswerButton, value string) kitButton {
+	return kitButton{Type: "button", Text: &kitText{Type: "plain_text", Text: b.label}, ActionID: b.actionID, Value: value}
 }
 
 func adviceQuestionMessage(room, repo, why, roomsURL string) (string, json.RawMessage) {
-	head := adviceWhyLine(why)
-	if repo != "" {
-		head = fmt.Sprintf("*%s*: %s", slackText(repo), head)
-	}
-	if roomsURL != "" {
-		url := strings.TrimSuffix(roomsURL, "/") + "/r/" + room
-		head += fmt.Sprintf(" (<%s|Room %s>)", url, room)
-	}
-	prompt := head + "\nWhat went wrong?"
-	row1 := make([]kitButton, 0, 4)
-	row2 := make([]kitButton, 0, 2)
-	for i, b := range adviceAnswerButtons {
-		btn := kitButton{
-			Type:     "button",
-			Text:     &kitText{Type: "plain_text", Text: b.label},
-			ActionID: b.actionID,
-			Value:    adviceAnswerValue(room, b.answer),
-		}
-		if i < 4 {
-			row1 = append(row1, btn)
-		} else {
-			row2 = append(row2, btn)
+	head := strings.TrimSpace(fmt.Sprintf("*%s*: %s", slackText(repo), adviceWhy[why]))
+	text := head + " " + openInMaku(roomsURL, room) + "\nWhat went wrong?"
+	var answers, others []kitButton
+	for _, b := range adviceAnswerButtons {
+		row := &answers
+		if b.answer == "closed" || b.answer == adviceStop {
+			row = &others
 		}
+		*row = append(*row, adviceButton(b, adviceAnswerValue(room, b.answer)))
 	}
-	blocks := []kitBlock{
-		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: prompt}},
-		{Type: "actions", BlockID: "maku_advice_answers", Elements: row1},
-		{Type: "actions", BlockID: "maku_advice_dismiss", Elements: row2},
-	}
-	raw, _ := json.Marshal(blocks)
-	return prompt, raw
+	raw, _ := json.Marshal([]any{
+		kitBlock{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
+		kitBlock{Type: "actions", BlockID: "maku_advice_answers", Elements: answers},
+		kitBlock{Type: "actions", BlockID: "maku_advice_dismiss", Elements: others},
+		cardBlock{Type: "context", Elements: []any{cardText{Type: cardMrkdwn, Text: "Maku asks at most once a day. Nobody else sees your answer."}}},
+	})
+	return text, raw
 }
 
 func adviceTipMessage(room string, tip *chat.AdviceTip, roomsURL string) (string, json.RawMessage) {
-	text := slackText(tip.Line)
-	if roomsURL != "" {
-		url := strings.TrimSuffix(roomsURL, "/") + "/r/" + room
-		text += fmt.Sprintf(" (<%s|Room %s>)", url, room)
-	}
-	blocks := []kitBlock{
+	text := fmt.Sprintf("*%s*: %s <%s|Source> · %s", slackText(tip.Repository), slackText(tip.Line), slackText(tip.Source), openInMaku(roomsURL, room))
+	keep := adviceButton(adviceAnswerButton{actionID: actionAdviceTipKeep, label: "Add to my next task"}, adviceTipValue("kept", room, tip.Entry, tip.Repository))
+	keep.Style = chat.StylePrimary
+	dismiss := adviceButton(adviceAnswerButton{actionID: actionAdviceTipDismiss, label: "Dismiss"}, adviceTipValue("dismissed", room, tip.Entry, tip.Repository))
+	raw, _ := json.Marshal([]kitBlock{
 		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
-		{
-			Type:    "actions",
-			BlockID: "maku_advice_tip",
-			Elements: []kitButton{
-				{
-					Type:     "button",
-					Text:     &kitText{Type: "plain_text", Text: "Add to my next task"},
-					ActionID: actionAdviceTipKeep,
-					Value:    adviceTipValue("kept", room, tip.Entry, tip.Repository),
-					Style:    chat.StylePrimary,
-				},
-				{
-					Type:     "button",
-					Text:     &kitText{Type: "plain_text", Text: "Dismiss"},
-					ActionID: actionAdviceTipDismiss,
-					Value:    adviceTipValue("dismissed", room, tip.Entry, tip.Repository),
-				},
-			},
-		},
-	}
-	raw, _ := json.Marshal(blocks)
+		{Type: "actions", BlockID: "maku_advice_tip", Elements: []kitButton{keep, dismiss}},
+	})
 	return text, raw
 }
 
@@ -182,45 +157,34 @@ func adviceInertMessage(text string) (string, json.RawMessage) {
 	return text, raw
 }
 
-// maybeSendAdviceDM checks GET /api/rooms/{id}/advice for the task's Slack starter when a
-// non-routine room ends. If ask == true, it sends a private DM to that user alone — never to a
-// channel and never to teammates — deduplicated per (room, user).
+// maybeSendAdviceDM asks a finished task's Slack starter what went wrong, as a private message to them
+// alone, when the broker says it is their one message of the day. The broker keeps count: a delivery Slack
+// or the broker repeats, and a restart of the App, send nothing twice.
 func (a *App) maybeSendAdviceDM(ctx context.Context, room string, th Thread) {
 	if a.Broker == nil || a.Slack == nil {
 		return
 	}
-	user := th.Author
-	if !userRE.MatchString(user) {
-		user = th.Filer
-	}
-	if !userRE.MatchString(user) {
+	user := th.actorFor("needs_author") // who asked for the task; nobody in the thread of one started outside Slack
+	if user == "" {
 		return
 	}
-	dedupKey := room + "\x00" + user
-	if !a.adviceAsked.add(dedupKey) {
-		return
-	}
-	adv, err := a.Broker.RoomAdvice(ctx, room, user)
+	adv, err := a.Broker.ClaimAdviceDM(ctx, room, user)
 	if err != nil {
-		a.adviceAsked.forget(dedupKey)
-		a.log().Warn("room advice fetch failed", "room", room, "err", err)
+		a.log().Warn("advice message claim failed", "room", room, "err", err)
 		return
 	}
 	if !adv.Ask {
-		a.adviceAsked.forget(dedupKey)
 		return
 	}
 	text, blocks := adviceQuestionMessage(room, th.Repository, adv.Why, a.RoomsURL)
-	// Always post directly to user (DM), never to th.Channel or any teammate.
 	if _, err := a.Slack.PostCard(ctx, user, "", text, blocks, nil); err != nil {
-		a.adviceAsked.forget(dedupKey)
-		a.log().Warn("advice DM post failed", "room", room, "err", err)
+		a.log().Warn("advice message post failed", "room", room, "err", err)
 	}
 }
 
-// adviceAction handles DM button clicks for the recommendations question and offered tip.
+// adviceAction is a press on the question or its tip.
 func (a *App) adviceAction(ctx context.Context, in interaction) string {
-	// Recommendations buttons live exclusively in private DMs.
+	// The question and its tip are sent to one person's DM only.
 	if !isDM(in.Channel) {
 		return "ignored"
 	}
@@ -264,51 +228,54 @@ func (a *App) adviceAction(ctx context.Context, in interaction) string {
 }
 
 func (a *App) handleAdviceAnswer(ctx context.Context, in interaction, room, answer string) string {
-	res, err := a.Broker.AnswerRoomAdvice(ctx, room, in.User, answer)
+	var res chat.RoomAdvice
+	var err error
+	if answer == adviceStop {
+		err = a.Broker.StopAdvice(ctx, in.User)
+	} else {
+		res, err = a.Broker.AnswerRoomAdvice(ctx, room, in.User, answer)
+	}
 	if err != nil {
-		a.log().Warn("advice answer failed", "room", room, "err", err)
-		return "error"
+		return a.adviceFailed(ctx, in, room, err)
 	}
-	var text string
-	var blocks json.RawMessage
+	text, blocks := adviceInertMessage("Noted.")
 	switch {
+	case answer == adviceStop:
+		text, blocks = adviceInertMessage(fmt.Sprintf("Maku will not ask you again. To change that, open <%s/system|System> in Maku.", strings.TrimSuffix(a.RoomsURL, "/")))
 	case res.Tip != nil:
 		text, blocks = adviceTipMessage(room, res.Tip, a.RoomsURL)
 	case answer == "closed":
-		text, blocks = adviceInertMessage("Dismissed.")
-	case answer == "fine":
-		text, blocks = adviceInertMessage("Got it — nothing was wrong.")
-	default:
-		text, blocks = adviceInertMessage("Noted.")
-	}
-	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks); err != nil {
-		a.log().Warn("advice DM update failed", "room", room, "err", err)
-		return "error"
+		text, blocks = adviceInertMessage("Closed.")
 	}
-	return "ok"
+	return a.adviceDone(ctx, in, room, text, blocks)
 }
 
 func (a *App) handleAdviceTip(ctx context.Context, in interaction, room, repo, entry, act string) string {
-	err := a.Broker.ActOnAdviceTip(ctx, in.User, chat.AdviceTipAction{
-		Repository: repo,
-		Entry:      entry,
-		Act:        act,
-		Room:       room,
-	})
-	if err != nil {
-		a.log().Warn("advice tip action failed", "room", room, "entry", entry, "act", act, "err", err)
-		return "error"
+	if err := a.Broker.ActOnAdviceTip(ctx, in.User, chat.AdviceTipAction{Repository: repo, Entry: entry, Act: act, Room: room}); err != nil {
+		return a.adviceFailed(ctx, in, room, err)
 	}
-	var line string
-	if act == "kept" {
-		line = fmt.Sprintf("Saved — this tip will show before your next task on *%s*.", slackText(repo))
-	} else {
-		line = fmt.Sprintf("Dismissed — this tip won't be suggested again for *%s*.", slackText(repo))
+	line := "It will be in your next request on *%s*."
+	if act == "dismissed" {
+		line = "Dismissed for 90 days on *%s*."
 	}
-	text, blocks := adviceInertMessage(line)
+	text, blocks := adviceInertMessage(fmt.Sprintf(line, slackText(repo)))
+	return a.adviceDone(ctx, in, room, text, blocks)
+}
+
+// adviceDone replaces the message a press was on with what came of it.
+func (a *App) adviceDone(ctx context.Context, in interaction, room, text string, blocks json.RawMessage) string {
 	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks); err != nil {
-		a.log().Warn("advice tip DM update failed", "room", room, "err", err)
+		a.log().Warn("advice message update failed", "room", room, "err", err)
 		return "error"
 	}
 	return "ok"
 }
+
+// adviceFailed leaves the message as it was, buttons included, and tells the person their press was lost.
+func (a *App) adviceFailed(ctx context.Context, in interaction, room string, err error) string {
+	a.log().Warn("advice press failed", "room", room, "action", in.ActionID, "err", err)
+	if err := a.Slack.PostEphemeral(ctx, in.Channel, in.User, "", adviceNotSaved); err != nil {
+		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
+	}
+	return "error"
+}
--- a/internal/chat/slack/app.go
+++ b/internal/chat/slack/app.go
@@ -102,11 +102,12 @@ type BrokerAPI interface {
 	// and bound Slack threads (GET /api/chat/comments/{room}/{seq}, POST /api/chat/comments, D9, D17).
 	GetComment(ctx context.Context, room string, seq int64) (chat.Comment, error)
 	PostComment(ctx context.Context, in chat.CommentRequest) (chat.CommentResult, error)
-	// RoomAdvice, AnswerRoomAdvice, ActOnAdviceTip, and AdviceDigest drive recommendations Stage 3
-	// Slack DM questions and weekly maintainer digests.
-	RoomAdvice(ctx context.Context, room, user string) (chat.RoomAdvice, error)
+	// The question after a task that went badly, asked by private message (advice.go), and the weekly
+	// line about a repository's suggestions (advice_digest.go).
+	ClaimAdviceDM(ctx context.Context, room, user string) (chat.RoomAdvice, error)
 	AnswerRoomAdvice(ctx context.Context, room, user, answer string) (chat.RoomAdvice, error)
 	ActOnAdviceTip(ctx context.Context, user string, act chat.AdviceTipAction) error
+	StopAdvice(ctx context.Context, user string) error
 	AdviceDigest(ctx context.Context, repository string, days int) (chat.AdviceDigest, error)
 }
 
@@ -189,7 +190,6 @@ type App struct {
 
 	events, deliveries seen // event_id and webhook-id
 	stepped            seen // rooms whose step-up line was already posted (WR4)
-	adviceAsked        seen // (room, user) tuples that already received an advice DM
 	// pauses is the pause card each room shows now (Phase 3), in this process only: a restart may
 	// post a pending pause's card once more, as Phase 2's stepped may repeat a step-up line.
 	pauses     pauseMemo
````

- [ ] **Step 5: Run the tests again**

```bash
go vet ./... && go test -count=1 ./internal/chat/... ./internal/app/slackapp && hack/slackdeps.sh
```

Expected: every test passes.

- [ ] **Step 6: Commit**

```bash
git add internal/chat
git commit -m "fix(slack): the question says why, how to stop it, and what came of a press"
```

## Task 4: The factory lets the Slack App read a sent fix

**Files:**
- Modify: `internal/factory/api/advice_fixes.go`
- Test: `internal/factory/api/advice_fixes_test.go`

**Interfaces:**
- Consumes: plan A's `GET /v1/advice/fixes/state`
- Produces: the same route for a chat app, on the repositories its configuration lists. It still cannot send

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/api/advice_fixes_test.go
+++ b/internal/factory/api/advice_fixes_test.go
@@ -22,7 +22,10 @@ import (
 func fixServer(rules RuleService, filer IssueFiler) http.Handler {
 	s, _ := evidenceServer(false)
 	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
+	s.Auth.(byToken)["runlore"] = authn.Principal{Kind: envelope.ActorSystem, ID: "system:runlore", Sponsored: true, Internal: true}
 	cfg := s.Cfg.(*config.Config)
+	cfg.API.Sponsored = []config.Sponsored{{Name: "slack-app", Repositories: []string{coordPrimary}}}
+	cfg.API.SystemRepositories = map[string][]string{BrokerPrincipal: {coordPrimary}}
 	cfg.RoomsURL, cfg.FactoryLogin = "https://rooms.example.com", "ogenki-agent-factory[bot]"
 	s.Owned = func(string) bool { return true }
 	s.Now = time.Now
@@ -148,6 +151,9 @@ func TestAdviceFixState(t *testing.T) {
 		"no such kind":       {"onlyreader", "kind=pull&number=1", http.StatusBadRequest},
 		"no number":          {"onlyreader", "kind=rule", http.StatusBadRequest},
 		"GitHub has no such": {"onlyreader", "kind=rule&number=99", http.StatusServiceUnavailable},
+		"the Slack App":      {"slack", "kind=rule&number=1", http.StatusOK},
+		"the broker itself":  {"system", "kind=rule&number=1", http.StatusOK},
+		"RunLore":            {"runlore", "kind=rule&number=1", http.StatusForbidden},
 	} {
 		if w := getAs(h, tc.token, "/v1/advice/fixes/state?repository="+coordPrimary+"&"+tc.query); w.Code != tc.want {
 			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.want)
@@ -155,6 +161,20 @@ func TestAdviceFixState(t *testing.T) {
 	}
 }
 
+// The Slack App reads what became of a fix on the repositories it serves; it sends none.
+func TestTheSlackAppOnlyReadsAFix(t *testing.T) {
+	gh := forgetest.NewFake()
+	gh.SetPR(forge.PR{Number: 1, State: "OPEN"})
+	if w := postAdviceFix(t, fixServer(&fakeRules{}, gh), "slack", fixBody("agents-scope", 3)); w.Code != http.StatusForbidden {
+		t.Errorf("it sends a fix: %d %s", w.Code, w.Body)
+	}
+	for _, who := range []string{"slack", "system"} {
+		if w := getAs(fixServer(nil, gh), who, "/v1/advice/fixes/state?repository="+coordOther+"&kind=rule&number=1"); w.Code != http.StatusForbidden {
+			t.Errorf("%s reads a repository it is not listed for: %d %s", who, w.Code, w.Body)
+		}
+	}
+}
+
 func TestAdviceFixValidationAndAuth(t *testing.T) {
 	valid := fixBody("agents-scope", 3)
 	rooms := func(ids string) string {
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./internal/factory/... && go test -count=1 ./internal/factory/api
```

Expected: `TestAdviceFixState` fails: `the Slack App: 403 {"error":"human_only"}`.

- [ ] **Step 3: Write the code**

````diff
--- a/internal/factory/api/advice_fixes.go
+++ b/internal/factory/api/advice_fixes.go
@@ -57,7 +57,8 @@ type adviceFixStateResponse struct {
 	At    time.Time `json:"at,omitzero"`
 }
 
-// adviceFixCaller is a person, or the broker for its local human. It writes the refusal otherwise.
+// adviceFixCaller is a person, or the broker for its local human; to read, also a chat app. It writes the
+// refusal otherwise.
 func (s *Server) adviceFixCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
 	p, err := s.Auth.Authenticate(r)
 	switch {
@@ -65,7 +66,7 @@ func (s *Server) adviceFixCaller(w http.ResponseWriter, r *http.Request) (authn.
 		refuse(w, http.StatusForbidden, "not_permitted")
 	case err != nil:
 		refuse(w, http.StatusUnauthorized, "unauthenticated")
-	case brokerRead(p):
+	case brokerRead(p), p.Sponsored && r.Method == http.MethodGet:
 		return p, true
 	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
 		refuse(w, http.StatusForbidden, "human_only")
@@ -75,12 +76,13 @@ func (s *Server) adviceFixCaller(w http.ResponseWriter, r *http.Request) (authn.
 	return p, false
 }
 
-// adviceFixRepository is the repository asked for, as the config spells it: one the caller reads and
-// this factory owns. It writes the refusal and returns "" otherwise.
+// adviceFixRepository is the repository asked for, as the config spells it: one this factory owns, and that
+// a person reads on GitHub, or the config lists for a caller that is no person. It writes the refusal and
+// returns "" otherwise.
 func (s *Server) adviceFixRepository(cfg *config.Config, w http.ResponseWriter, r *http.Request, p authn.Principal, asked string) string {
-	broker := brokerRead(p)
+	person := p.Kind == envelope.ActorHuman
 	repo := s.configured(cfg, asked)
-	if !broker {
+	if person {
 		if repo = s.readable(cfg, w, r, p, asked); repo == "" {
 			return ""
 		}
@@ -89,7 +91,11 @@ func (s *Server) adviceFixRepository(cfg *config.Config, w http.ResponseWriter,
 		refuse(w, http.StatusNotFound, "not_found")
 		return ""
 	}
-	if broker && !slices.ContainsFunc(cfg.API.SystemRepositories[BrokerPrincipal], func(allowed string) bool { return strings.EqualFold(allowed, repo) }) {
+	listed := cfg.API.SystemRepositories[p.ID]
+	if sp := cfg.SponsoredBy(p.ID); sp != nil {
+		listed = sp.Repositories
+	}
+	if !person && !slices.ContainsFunc(listed, func(allowed string) bool { return strings.EqualFold(allowed, repo) }) {
 		refuse(w, http.StatusForbidden, "not_permitted")
 		return ""
 	}
````

- [ ] **Step 4: Run the tests again**

```bash
go vet ./internal/factory/... && go test -count=1 ./internal/factory/api
```

Expected: every test passes.

- [ ] **Step 5: Commit**

```bash
git add internal/factory
git commit -m "feat(factory): the Slack App can read what became of a sent fix"
```

## Task 5: The weekly line

**Files:**
- Modify: `internal/chat/advice.go`
- Test: `internal/chat/advice_test.go`
- Modify: `internal/chat/slack/advice_digest.go`
- Test: `internal/chat/slack/advice_digest_test.go`
- Modify: `internal/chat/slack/app.go`
- Test: `internal/chat/slack/app_test.go`
- Modify: `internal/chat/slack/config.go`
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/humanapi/advice_digest.go`
- Test: `internal/humanapi/advice_digest_test.go`
- Test: `internal/humanapi/advice_dm_test.go`
- Test: `internal/humanapi/advice_test.go`
- Modify: `internal/store/advice.go`
- Test: `internal/store/advice_fixes_test.go`

**Interfaces:**
- Consumes: `settleFixes` (plan A), `setupChecks` (plan B) and the route of Task 4
- Produces: `GET /api/advice/digest?repository=` → `{"open": bool}`; `Broker.OpenSuggestions(ctx, repository) (bool, error)`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/chat/advice_test.go
+++ b/internal/chat/advice_test.go
@@ -8,6 +8,7 @@ import (
 	"net/http"
 	"net/http/httptest"
 	"slices"
+	"strconv"
 	"testing"
 )
 
@@ -81,11 +82,11 @@ func TestBrokerAdviceMethods(t *testing.T) {
 			}
 			w.WriteHeader(http.StatusNoContent)
 		case r.Method == http.MethodGet && r.URL.Path == "/api/advice/digest":
-			if r.URL.Query().Get("repository") != "acme/web" || r.URL.Query().Get("days") != "7" {
-				http.Error(w, "bad query", http.StatusBadRequest)
+			if r.URL.Query().Get("repository") == "acme/down" {
+				http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
 				return
 			}
-			_, _ = w.Write([]byte(`{"repository":"acme/web","days":7,"answers":{"off_course":2},"tipsOffered":2,"tipsUsed":1,"tipsKept":1,"tipsDismissed":0,"fixesSent":0}`))
+			_, _ = w.Write([]byte(`{"open":` + strconv.FormatBool(r.URL.Query().Get("repository") == "acme/web") + `}`))
 		default:
 			http.NotFound(w, r)
 		}
@@ -108,9 +109,9 @@ func TestBrokerAdviceMethods(t *testing.T) {
 		t.Fatalf("ActOnAdviceTip: %v", err)
 	}
 
-	// GET digest
-	dig, err := b.AdviceDigest(t.Context(), "acme/web", 7)
-	if err != nil || dig.Repository != "acme/web" || dig.Days != 7 || dig.Answers["off_course"] != 2 || dig.TipsUsed != 1 {
-		t.Fatalf("AdviceDigest: %+v, err=%v", dig, err)
+	for repo, want := range map[string]bool{"acme/web": true, "acme/quiet": false, "acme/down": false} {
+		if open, err := b.OpenSuggestions(t.Context(), repo); open != want || (err != nil) != (repo == "acme/down") {
+			t.Errorf("OpenSuggestions(%s) = %v, %v", repo, open, err)
+		}
 	}
 }
--- a/internal/chat/slack/advice_digest_test.go
+++ b/internal/chat/slack/advice_digest_test.go
@@ -3,97 +3,78 @@
 package slack
 
 import (
+	"errors"
 	"os"
 	"path/filepath"
 	"strings"
 	"testing"
 	"time"
-
-	"github.com/Smana/maku/internal/chat"
 )
 
-func TestAdviceDigestWeeklyScheduleDedupAndQuietSkip(t *testing.T) {
-	now := time.Date(2026, 11, 23, 9, 0, 15, 0, time.UTC) // Monday 09:00:15 UTC
-	rig := newAppRig(t, Channel{
-		Repositories: []string{"Smana/maku", "Smana/quiet"},
-		MaxCostUSD:   2,
-		AdviceDigest: &AdviceDigestConfig{
-			Enabled: true,
-			Cron:    DefaultAdviceDigestCron,
-		},
-	})
-	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
-		"Smana/maku": {
-			Repository:  "Smana/maku",
-			Days:        7,
-			Answers:     map[string]int{"off_course": 3, "not_done": 1},
-			TipsOffered: 4,
-			TipsUsed:    2,
-			FixesSent:   1,
-		},
-		"Smana/quiet": {
-			Repository: "Smana/quiet",
-			Days:       7,
-			Answers:    map[string]int{},
-		},
+// digestChannel is C03, which serves three repositories, at a time of the tests' own.
+func digestChannel(t *testing.T, cfg *AdviceDigestConfig) (*appRig, func(time.Time) []post) {
+	t.Helper()
+	rig := newAppRig(t, Channel{Repositories: []string{"acme/web", "acme/api", "acme/docs"}, MaxCostUSD: 2, AdviceDigest: cfg})
+	return rig, func(at time.Time) []post {
+		before := len(rig.posts())
+		rig.app.Now = func() time.Time { return at }
+		rig.app.runDigestTick(t.Context())
+		return rig.posts()[before:]
 	}
+}
 
-	// Non-matching minute posts nothing.
-	rig.app.Now = func() time.Time { return now.Add(-time.Minute) }
-	rig.app.runDigestTick(t.Context())
-	if len(rig.posts()) != 0 {
-		t.Fatalf("non-matching minute posted: %+v", rig.posts())
-	}
+var monday = time.Date(2026, 11, 23, 9, 0, 15, 0, time.UTC) // 09:00:15
 
-	// Matching minute fires once; second tick in the same minute is deduplicated.
-	rig.app.Now = func() time.Time { return now }
-	rig.app.runDigestTick(t.Context())
-	rig.app.Now = func() time.Time { return now.Add(30 * time.Second) }
-	rig.app.runDigestTick(t.Context())
-	posts := rig.posts()
-	if len(posts) != 1 {
-		t.Fatalf("posts = %d, want 1", len(posts))
-	}
-	p := posts[0]
-	if p.channel != "C03" || p.thread != "" || len(p.blocks) == 0 {
-		t.Fatalf("unexpected post target/blocks: %+v", p)
-	}
-	blocksStr := string(p.blocks)
-	for _, want := range []string{"Weekly recommendations digest (7d)", "Smana/maku", "off course: 3", "not really done: 1", "tips 4 offered / 2 used", "1 fixes sent"} {
-		if !strings.Contains(blocksStr, want) {
-			t.Errorf("digest blocks missing %q: %s", want, blocksStr)
-		}
+func TestTheWeeklyLineNamesTheRepositories(t *testing.T) {
+	rig, tick := digestChannel(t, &AdviceDigestConfig{Enabled: true, Cron: DefaultAdviceDigestCron})
+	rig.broker.suggestions = map[string]bool{"acme/web": true, "acme/docs": true}
+	if got := tick(monday.Add(-time.Minute)); len(got) != 0 {
+		t.Fatalf("a minute early: %+v", got)
 	}
-	if strings.Contains(blocksStr, "Smana/quiet") {
-		t.Errorf("quiet repo should be omitted from digest: %s", blocksStr)
+	got := tick(monday)
+	want := "*acme/web* has open suggestions for its maintainers. <https://rooms.example/policies/acme/web?tab=suggestions|See them>\n" +
+		"*acme/docs* has open suggestions for its maintainers. <https://rooms.example/policies/acme/docs?tab=suggestions|See them>"
+	if len(got) != 1 || got[0].channel != "C03" || got[0].thread != "" || got[0].text != want {
+		t.Fatalf("posted %+v, want %q", got, want)
 	}
-
-	// Next Monday with zero activity across all repos skips posting.
-	rig.app.Now = func() time.Time { return now.Add(7 * 24 * time.Hour) }
-	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
-		"Smana/maku":  {Repository: "Smana/maku", Days: 7, Answers: map[string]int{}},
-		"Smana/quiet": {Repository: "Smana/quiet", Days: 7, Answers: map[string]int{}},
+	if again := tick(monday.Add(30 * time.Second)); len(again) != 0 {
+		t.Errorf("twice in the same minute: %+v", again)
 	}
-	rig.app.runDigestTick(t.Context())
-	if len(rig.posts()) != 1 {
-		t.Fatalf("quiet week should not post: %+v", rig.posts())
+	rig.broker.suggestions = nil
+	if quiet := tick(monday.Add(7 * 24 * time.Hour)); len(quiet) != 0 {
+		t.Errorf("a week with nothing open: %+v", quiet)
+	}
+}
+
+func TestTheWeeklyLineIsOffUnlessTurnedOn(t *testing.T) {
+	for name, cfg := range map[string]*AdviceDigestConfig{"not configured": nil, "not enabled": {Cron: DefaultAdviceDigestCron}} {
+		rig, tick := digestChannel(t, cfg)
+		rig.broker.suggestions = map[string]bool{"acme/web": true}
+		if got := tick(monday); len(got) != 0 {
+			t.Errorf("%s: %+v", name, got)
+		}
 	}
 }
 
-func TestAdviceDigestOffByDefault(t *testing.T) {
-	now := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
-	rig := newAppRig(t, Channel{
-		Repositories: []string{"Smana/maku"},
-		MaxCostUSD:   2,
-		// AdviceDigest omitted -> off by default.
-	})
-	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
-		"Smana/maku": {Repository: "Smana/maku", Days: 7, Answers: map[string]int{"off_course": 5}, TipsOffered: 5},
-	}
-	rig.app.Now = func() time.Time { return now }
-	rig.app.runDigestTick(t.Context())
-	if len(rig.posts()) != 0 {
-		t.Fatalf("disabled digest posted: %+v", rig.posts())
+func TestTheWeeklyLineTriesAgainWithinItsMinute(t *testing.T) {
+	rig, tick := digestChannel(t, &AdviceDigestConfig{Enabled: true, Cron: DefaultAdviceDigestCron})
+	rig.broker.suggestions = map[string]bool{"acme/web": true, "acme/docs": true}
+	down := errors.New("down")
+	rig.broker.suggestionErr = map[string]error{"acme/web": down, "acme/api": down, "acme/docs": down}
+	if got := tick(monday); len(got) != 0 {
+		t.Fatalf("with the broker down: %+v", got)
+	}
+	rig.broker.suggestionErr = map[string]error{"acme/web": down}
+	rig.slack.failPosts = 1
+	if got := tick(monday.Add(10 * time.Second)); len(got) != 0 {
+		t.Fatalf("with Slack down: %+v", got)
+	}
+	// A repository that still cannot be read costs its own line, and brings no second message.
+	if got := tick(monday.Add(20 * time.Second)); len(got) != 1 || strings.Contains(got[0].text, "acme/web") || !strings.Contains(got[0].text, "acme/docs") {
+		t.Fatalf("with one repository unread: %+v", got)
+	}
+	if got := tick(monday.Add(30 * time.Second)); len(got) != 0 {
+		t.Fatalf("a second message: %+v", got)
 	}
 }
 
--- a/internal/chat/slack/app_test.go
+++ b/internal/chat/slack/app_test.go
@@ -359,8 +359,8 @@ type stubBroker struct {
 	adviceAnsErr  error
 	adviceTips    []adviceTipCall
 	adviceTipErr  error
-	adviceDigests map[string]chat.AdviceDigest // key: repo
-	adviceDigErr  error
+	suggestions   map[string]bool  // repo: it has one open
+	suggestionErr map[string]error // repo
 }
 
 type adviceAnswerCall struct {
@@ -407,22 +407,10 @@ func (b *stubBroker) ActOnAdviceTip(_ context.Context, user string, act chat.Adv
 	return b.adviceTipErr
 }
 
-func (b *stubBroker) AdviceDigest(_ context.Context, repository string, days int) (chat.AdviceDigest, error) {
+func (b *stubBroker) OpenSuggestions(_ context.Context, repository string) (bool, error) {
 	b.mu.Lock()
 	defer b.mu.Unlock()
-	if b.adviceDigErr != nil {
-		return chat.AdviceDigest{}, b.adviceDigErr
-	}
-	if d, ok := b.adviceDigests[repository]; ok {
-		if d.Repository == "" {
-			d.Repository = repository
-		}
-		if d.Days == 0 {
-			d.Days = days
-		}
-		return d, nil
-	}
-	return chat.AdviceDigest{Repository: repository, Days: days, Answers: map[string]int{}}, nil
+	return b.suggestions[repository], b.suggestionErr[repository]
 }
 
 func (b *stubBroker) RoutineDigest(_ context.Context, _ []string, _ string) (RoutineDigest, error) {
--- a/internal/humanapi/advice_digest_test.go
+++ b/internal/humanapi/advice_digest_test.go
@@ -4,15 +4,17 @@ package humanapi
 
 import (
 	"context"
-	"encoding/json"
+	"errors"
+	"fmt"
 	"net/http"
 	"strings"
 	"testing"
 	"time"
 
+	"github.com/Smana/maku/internal/advice"
 	"github.com/Smana/maku/internal/authn"
-	"github.com/Smana/maku/internal/envelope"
-	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/runrequest"
+	"github.com/Smana/maku/internal/skillrec"
 	"github.com/Smana/maku/internal/store"
 )
 
@@ -31,70 +33,71 @@ func (f fakeChatLinkLookup) ChatLink(_ context.Context, provider, workspace, use
 	return sub, ok, nil
 }
 
-func TestAdviceDigestMaintainerOnlyAndAggregateOnly(t *testing.T) {
-	st := newFakeAdvice()
-	_ = st.AnswerAdvice(t.Context(), "human:alice", roomID, "off_course")
-	_ = st.AnswerAdvice(t.Context(), "human:bob", roomID, "not_done")
-	_, _ = st.OfferTip(t.Context(), store.Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID})
-	_, _ = st.ActOnTip(t.Context(), "human:alice", "acme/web", "scope", "used")
-	_, _ = st.OfferTip(t.Context(), store.Tip{Principal: "human:bob", Repository: "acme/web", Entry: "acceptance-check", Pain: "not_done", RoomID: roomID})
-	_, _ = st.ActOnTip(t.Context(), "human:bob", "acme/web", "acceptance-check", "kept")
-
-	r := repoRoom(roomID, "acme/web")
-	entries := mustCatalogue(t)
-	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
-		w := world(map[string][]string{"acme/web": {"alice", "bob"}})
-		w.writes = map[string][]string{"acme/web": {"bob"}}
-		w.gate(s)
-		s.Rooms = roomClient(t, r)
-		s.Advice, s.AdviceEntries = st, entries
-		s.Sponsored = fakeStaticAuth{p: authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}}
-		s.SponsoredRepositories = map[string]map[string]bool{
-			"system:slack-app": {"acme/web": true},
+func TestTheDigestSaysOnlyThatSomethingIsOpen(t *testing.T) {
+	now := time.Now().UTC()
+	sent := func(state string) func(*Server, *fakeAdvice) {
+		return func(s *Server, st *fakeAdvice) {
+			_ = st.RecordAdviceFixSent(t.Context(), store.AdviceFix{Repository: "acme/web", FixID: "agents-scope", Pain: advice.OffCourse, Kind: "rule",
+				URL: "https://github.com/acme/web/pull/57"}, now)
+			s.AdviceFixes = &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: state, At: now}}
 		}
-	})
-
-	// Non-maintainer human gets 403.
-	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", as("alice", false)); code != http.StatusForbidden {
-		t.Fatalf("non-maintainer got %d, want 403", code)
 	}
-
-	// Maintainer gets 200 with aggregate counts only and zero individual identifiers.
-	code, body := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", as("bob", false))
-	if code != http.StatusOK {
-		t.Fatalf("maintainer got %d: %s", code, body)
-	}
-	for _, forbidden := range []string{"alice", "bob", "human:", roomID} {
-		if strings.Contains(body, forbidden) {
-			t.Errorf("digest leaked individual identifier %q: %s", forbidden, body)
+	setup := func(dismissed bool) func(*Server, *fakeAdvice) {
+		return func(s *Server, _ *fakeAdvice) {
+			rs := newFakeReadinessStore(nil)
+			if dismissed {
+				_ = rs.DismissAdviceReadiness(t.Context(), "human:maint", "acme/web", now)
+			}
+			s.Readiness, s.ReadinessCheck = rs, &fakeReadinessInspector{}
 		}
 	}
-	var got adviceDigestAnswer
-	if err := json.Unmarshal([]byte(body), &got); err != nil {
-		t.Fatalf("decode digest: %v", err)
-	}
-	if got.Repository != "acme/web" || got.Days != 7 || got.Answers["off_course"] != 1 || got.Answers["not_done"] != 1 ||
-		got.TipsOffered != 2 || got.TipsUsed != 1 || got.TipsKept != 1 {
-		t.Fatalf("unexpected digest: %+v", got)
-	}
-
-	// Sponsored chat app allowed for acme/web gets 200; disallowed repo gets 403.
-	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", http.Header{"Authorization": {"Bearer slack-tok"}}); code != http.StatusOK {
-		t.Fatalf("sponsored allowed repo got %d, want 200", code)
+	lint := []store.EvidenceCount{{Item: "lint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}}
+	key := skillrec.CICards([]skillrec.CIFailure{{Check: "lint", Count: 3}})[0].Key
+	failing := func(dismissals map[string]time.Time) func(*Server, *fakeAdvice) {
+		return func(s *Server, _ *fakeAdvice) {
+			s.Skills, s.SkillCatalogue = &memSkillStore{}, memSkillCatalogue{err: errors.New("not a person")}
+			s.Recommendations = &fakeRecs{ci: lint, dismissals: dismissals}
+		}
 	}
-	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/other&days=7", "", http.Header{"Authorization": {"Bearer slack-tok"}}); code != http.StatusForbidden {
-		t.Fatalf("sponsored disallowed repo got %d, want 403", code)
+	for _, c := range []struct {
+		name string
+		with func(*Server, *fakeAdvice)
+		open bool
+	}{
+		{"nothing", func(*Server, *fakeAdvice) {}, false},
+		{"a sent fix, open on GitHub", sent(runrequest.AdviceFixOpen), true},
+		{"a sent fix, merged since", sent(runrequest.AdviceFixDone), false},
+		{"a sent fix, closed since", sent(runrequest.AdviceFixClosed), false},
+		{"a problem that repeats, not sent yet", func(_ *Server, st *fakeAdvice) { repeat(st, now, advice.OffCourse, "dev1", "dev2", "maint") }, false},
+		{"a setup check", setup(false), true},
+		{"a setup check, dismissed", setup(true), false},
+		{"a check that keeps failing", failing(nil), true},
+		{"that suggestion, dismissed", failing(map[string]time.Time{key: now}), false},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			st := newFakeAdvice()
+			e := slackAdvice(t, st, "public", closedUnmerged())
+			c.with(e.srv, st)
+			code, body := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=Acme/Web", "", asSlack)
+			if want := fmt.Sprintf(`{"open":%v}`, c.open); code != http.StatusOK || strings.TrimSpace(body) != want {
+				t.Errorf("%d %s, want %s", code, body, want)
+			}
+		})
 	}
+}
 
-	// Bad parameters get 400.
-	for _, path := range []string{
-		"/api/advice/digest",
-		"/api/advice/digest?repository=not-a-repo",
-		"/api/advice/digest?repository=acme/web&days=0",
-		"/api/advice/digest?repository=acme/web&days=91",
+func TestTheDigestIsTheChatAppsOnly(t *testing.T) {
+	e := slackAdvice(t, newFakeAdvice(), "public", closedUnmerged())
+	for name, c := range map[string]struct {
+		query string
+		h     http.Header
+	}{
+		"a person":                       {"acme/web", header("dev1")},
+		"a repository it does not serve": {"acme/other", asSlack},
+		"no repository":                  {"", asSlack},
 	} {
-		if code, _ := doReq(t, e, http.MethodGet, path, "", as("bob", false)); code != http.StatusBadRequest {
-			t.Errorf("%s got %d, want 400", path, code)
+		if code, body := doReq(t, e, http.MethodGet, "/api/advice/digest?repository="+c.query, "", c.h); code != http.StatusForbidden {
+			t.Errorf("%s: %d %s, want 403", name, code, body)
 		}
 	}
 }
--- a/internal/humanapi/advice_dm_test.go
+++ b/internal/humanapi/advice_dm_test.go
@@ -32,7 +32,7 @@ func slackAdvice(t *testing.T, st *fakeAdvice, dataClass string, f envelope.Task
 			Payload: envelope.TaskStatePayload(f),
 		}}
 		s.Advice, s.AdviceEntries = st, entries
-		s.Sponsored = fakeStaticAuth{p: authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}}
+		s.Sponsored = fakeStaticAuth{p: authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "slack-tok", Expiry: time.Now().Add(time.Hour)}}
 		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
 		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{"slack|T01ABC|U01DEV": "dev1", "slack|T01ABC|U02PEER": "dev2"}}
 		s.ChatProof = &ChatProof{
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -368,47 +368,6 @@ func (f *fakeAdvice) SetAdvicePrefs(ctx context.Context, principal string, ask,
 	return nil
 }
 
-func (f *fakeAdvice) AdviceDigest(_ context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error) {
-	f.mu.Lock()
-	defer f.mu.Unlock()
-	out := store.AdviceDigest{Answers: map[string]int{}}
-	roomSet := make(map[string]bool, len(roomIDs))
-	for _, id := range roomIDs {
-		roomSet[id] = true
-	}
-	for k, a := range f.answers {
-		_, room, ok := strings.Cut(k, "|")
-		if ok && roomSet[room] && a.Answer != "" {
-			out.Answers[a.Answer]++
-		}
-	}
-	repo := strings.ToLower(repository)
-	for _, tip := range f.tips {
-		if tip.Repository != repo {
-			continue
-		}
-		if !tip.UpdatedAt.IsZero() && tip.UpdatedAt.Before(since) {
-			continue
-		}
-		out.TipsOffered++
-		switch tip.State {
-		case "used":
-			out.TipsUsed++
-		case "dismissed":
-			out.TipsDismissed++
-		}
-		if tip.Kept {
-			out.TipsKept++
-		}
-	}
-	for _, fix := range f.fixes {
-		if strings.ToLower(fix.Repository) == repo && fix.SentAt != nil && !fix.SentAt.Before(since) {
-			out.FixesSent++
-		}
-	}
-	return out, nil
-}
-
 func mustCatalogue(t *testing.T) []advice.Entry {
 	t.Helper()
 	entries, err := advice.Catalogue(nil)
--- a/internal/store/advice_fixes_test.go
+++ b/internal/store/advice_fixes_test.go
@@ -185,52 +185,3 @@ func TestPainWindowCountsFinishedTasks(t *testing.T) {
 		t.Fatalf("counts = %+v %v, want 2 of 4", got, err)
 	}
 }
-
-func TestAdviceDigestCountsFixesSent(t *testing.T) {
-	ctx := t.Context()
-	s, _, _, _ := open(t)
-	now := time.Now().UTC().Truncate(time.Second)
-
-	// In-window sent fix on acme/web (should count).
-	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
-		Repository: "Acme/Web",
-		FixID:      "agents-scope",
-		Pain:       "off_course",
-		Kind:       "rule",
-		URL:        "https://github.com/acme/web/pull/57",
-	}, now.Add(-2*24*time.Hour)); err != nil {
-		t.Fatal(err)
-	}
-	// Out-of-window sent fix on acme/web (should not count).
-	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
-		Repository: "acme/web",
-		FixID:      "agents-small-diffs",
-		Pain:       "hard_to_review",
-		Kind:       "rule",
-		URL:        "https://github.com/acme/web/pull/41",
-	}, now.Add(-14*24*time.Hour)); err != nil {
-		t.Fatal(err)
-	}
-	// Dismissed fix on acme/web (sent_at is NULL -> should not count).
-	if err := s.DismissAdviceFix(ctx, "acme/web", "declared-checks", "not_done", "issue", now.Add(-1*24*time.Hour)); err != nil {
-		t.Fatal(err)
-	}
-	// In-window sent fix on another repo (should not count for acme/web).
-	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
-		Repository: "acme/other",
-		FixID:      "agents-scope",
-		Pain:       "off_course",
-		Kind:       "rule",
-		URL:        "https://github.com/acme/other/pull/9",
-	}, now.Add(-1*24*time.Hour)); err != nil {
-		t.Fatal(err)
-	}
-
-	got, err := s.AdviceDigest(ctx, "Acme/Web", nil, now.Add(-7*24*time.Hour))
-	if err != nil {
-		t.Fatal(err)
-	}
-	if got.FixesSent != 1 {
-		t.Fatalf("FixesSent = %d, want 1", got.FixesSent)
-	}
-}
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./... && go test -count=1 ./internal/store ./internal/humanapi ./internal/chat/... ./internal/app/slackapp
```

Expected: the build of `internal/chat` fails with `b.OpenSuggestions undefined`, and those of `internal/chat/slack` and `internal/humanapi` with `missing method AdviceDigest`.

- [ ] **Step 3: Yes or no, from the broker**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -34,7 +34,6 @@ type AdviceStore interface {
 	MarkTipsSeen(ctx context.Context, principal string) error
 	AdvicePrefs(ctx context.Context, principal string) (store.AdvicePrefs, error)
 	SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error
-	AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error)
 	RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error)
 	AdviceFixes(ctx context.Context, repositories []string) ([]store.AdviceFix, error)
 	AdviceFixByKey(ctx context.Context, repository, fixID string) (store.AdviceFix, bool, error)
--- a/internal/humanapi/advice_digest.go
+++ b/internal/humanapi/advice_digest.go
@@ -5,126 +5,56 @@ package humanapi
 import (
 	"context"
 	"net/http"
-	"strconv"
+	"slices"
 	"strings"
-	"time"
 
-	"sigs.k8s.io/controller-runtime/pkg/client"
-
-	"github.com/Smana/maku/api/v1alpha1"
-	"github.com/Smana/maku/internal/envelope"
-)
-
-const (
-	defaultAdviceDigestDays = 7
-	maxAdviceDigestDays     = 90
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/store"
 )
 
-type adviceDigestAnswer struct {
-	Repository    string         `json:"repository"`
-	Days          int            `json:"days"`
-	Answers       map[string]int `json:"answers"`
-	TipsOffered   int            `json:"tipsOffered"`
-	TipsUsed      int            `json:"tipsUsed"`
-	TipsKept      int            `json:"tipsKept"`
-	TipsDismissed int            `json:"tipsDismissed"`
-	FixesSent     int            `json:"fixesSent"`
-}
-
-// adviceDigest serves GET /api/advice/digest?repository=<owner/name>&days=7: maintainer-only
-// aggregate counts for one repository over the trailing window (answers by pain kind, tips
-// offered/used/kept/dismissed, fixes sent). It never names or lists any individual.
+// adviceDigest serves GET /api/advice/digest?repository=owner/name to a chat app, on the repositories it
+// serves: {"open": true} when the repository has a suggestion open. It never says which, how many, or whose
+// tasks brought it.
 func (s *Server) adviceDigest(w http.ResponseWriter, r *http.Request) {
-	repo := strings.TrimSpace(r.URL.Query().Get("repository"))
-	if repo == "" || len(repo) > 140 || !repositoryRE.MatchString(repo) {
-		http.Error(w, "repository must be owner/name", http.StatusBadRequest)
+	p, _, ok := s.chatCaller(w, r)
+	if !ok || !s.readAllowed(w, r, p) {
 		return
 	}
-	days := defaultAdviceDigestDays
-	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
-		n, err := strconv.Atoi(raw)
-		if err != nil || n < 1 || n > maxAdviceDigestDays {
-			http.Error(w, "days must be between 1 and 90", http.StatusBadRequest)
-			return
-		}
-		days = n
+	repo := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("repository")))
+	if !s.sponsoredRepoAllowed(p.ID, repo) {
+		http.Error(w, "not permitted", http.StatusForbidden)
+		return
 	}
-
 	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
 	defer cancel()
-
-	if p, ok := s.sponsoredPrincipal(r); ok {
-		if p.Internal || !s.readAllowed(w, r, p) {
-			if p.Internal {
-				http.Error(w, "not permitted", http.StatusForbidden)
-			}
-			return
-		}
-		if !s.sponsoredRepoAllowed(p.ID, repo) {
-			http.Error(w, "not permitted", http.StatusForbidden)
-			return
-		}
-	} else {
-		p, ok := s.principal(w, r)
-		if !ok || !s.readAllowed(w, r, p) {
-			return
-		}
-		if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
-			http.Error(w, "not permitted", http.StatusForbidden)
-			return
-		}
-		_, write, _, err := s.skillRepoStanding(ctx, p, repo)
-		switch {
-		case err != nil:
-			s.adviceDown(w, r, err)
-			return
-		case !write:
-			http.Error(w, "not permitted", http.StatusForbidden)
-			return
-		}
-	}
-
-	roomIDs, err := s.adviceRepoRooms(ctx, repo)
+	open, err := s.openSuggestions(ctx, p, repo)
 	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-	since := s.now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
-	got, err := s.Advice.AdviceDigest(ctx, strings.ToLower(repo), roomIDs, since)
-	if err != nil {
-		s.adviceDown(w, r, err)
-		return
-	}
-	answers := got.Answers
-	if answers == nil {
-		answers = map[string]int{}
-	}
-	w.Header().Set("Cache-Control", "no-store")
-	writeJSON(w, adviceDigestAnswer{
-		Repository:    strings.ToLower(repo),
-		Days:          days,
-		Answers:       answers,
-		TipsOffered:   got.TipsOffered,
-		TipsUsed:      got.TipsUsed,
-		TipsKept:      got.TipsKept,
-		TipsDismissed: got.TipsDismissed,
-		FixesSent:     got.FixesSent,
-	})
+	writeJSON(w, map[string]bool{"open": open})
 }
 
-func (s *Server) adviceRepoRooms(ctx context.Context, repo string) ([]string, error) {
-	if s.Rooms == nil {
-		return nil, nil
+// openSuggestions reports whether repo's Suggestions tab has one that Maku sees with nobody signed in: a sent
+// fix still open on GitHub, a setup check, or a skill for a check that keeps failing. A fix nobody has sent
+// yet is private to the people whose tasks brought it, so it does not count.
+func (s *Server) openSuggestions(ctx context.Context, p authn.Principal, repo string) (bool, error) {
+	fixes, err := s.Advice.AdviceFixes(ctx, []string{repo})
+	if err != nil {
+		return false, err
 	}
-	var list v1alpha1.RoomList
-	if err := s.Rooms.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
-		return nil, err
+	s.settleFixes(ctx, p, fixes)
+	if slices.ContainsFunc(fixes, func(f store.AdviceFix) bool { return f.State == "sent" }) {
+		return true, nil
 	}
-	var ids []string
-	for i := range list.Items {
-		if strings.EqualFold(list.Items[i].Spec.Repository, repo) {
-			ids = append(ids, list.Items[i].Name)
+	if s.Readiness != nil && s.ReadinessCheck != nil {
+		if found, err := s.setupChecks(ctx, repo); err != nil || len(found) > 0 {
+			return len(found) > 0, err
 		}
 	}
-	return ids, nil
+	if !s.skillsEnabled() || s.Recommendations == nil {
+		return false, nil
+	}
+	cards, _, err := s.cardsForRepo(ctx, p, repo)
+	return len(cards) > 0, err
 }
````

- [ ] **Step 4: The counts leave the store**

````diff
--- a/internal/store/advice.go
+++ b/internal/store/advice.go
@@ -40,64 +40,6 @@ type AdvicePrefs struct{ Ask, Start bool }
 // and the tip the task brought them.
 type AdviceAnswer struct{ Answer, Entry string }
 
-// AdviceDigest holds aggregate-only recommendations counts for one repository over a window.
-// It never carries principals, user names, room ids, or free text.
-type AdviceDigest struct {
-	Answers       map[string]int
-	TipsOffered   int
-	TipsUsed      int
-	TipsKept      int
-	TipsDismissed int
-	FixesSent     int
-}
-
-// AdviceDigest aggregates answer counts (by pain kind), tip counts, and fixes sent for one
-// repository since since. It selects only aggregate counts — never principals, user names, or
-// room ids.
-func (s *Store) AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (AdviceDigest, error) {
-	out := AdviceDigest{Answers: map[string]int{}}
-	if len(roomIDs) > 0 {
-		rows, err := s.pool.Query(ctx, `SELECT answer, COUNT(*) FROM advice_answers
-			WHERE room_id = ANY($1) AND asked_at >= $2 AND answer <> ''
-			GROUP BY answer`, roomIDs, since.UTC())
-		if err != nil {
-			return AdviceDigest{}, fmt.Errorf("store: advice digest answers: %w", err)
-		}
-		for rows.Next() {
-			var ans string
-			var n int
-			if err := rows.Scan(&ans, &n); err != nil {
-				rows.Close()
-				return AdviceDigest{}, fmt.Errorf("store: advice digest answers scan: %w", err)
-			}
-			out.Answers[ans] = n
-		}
-		if err := rows.Err(); err != nil {
-			return AdviceDigest{}, fmt.Errorf("store: advice digest answers: %w", err)
-		}
-	}
-	repo := strings.ToLower(repository)
-	sinceUTC := since.UTC()
-	err := s.pool.QueryRow(ctx, `SELECT
-			COUNT(*),
-			COUNT(*) FILTER (WHERE state = 'used'),
-			COUNT(*) FILTER (WHERE kept),
-			COUNT(*) FILTER (WHERE state = 'dismissed')
-		FROM advice_tips
-		WHERE repository = $1 AND updated_at >= $2`, repo, sinceUTC).
-		Scan(&out.TipsOffered, &out.TipsUsed, &out.TipsKept, &out.TipsDismissed)
-	if err != nil {
-		return AdviceDigest{}, fmt.Errorf("store: advice digest tips: %w", err)
-	}
-	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)
-		FROM advice_fixes
-		WHERE repository = $1 AND sent_at IS NOT NULL AND sent_at >= $2`, repo, sinceUTC).
-		Scan(&out.FixesSent); err != nil {
-		return AdviceDigest{}, fmt.Errorf("store: advice digest fixes: %w", err)
-	}
-	return out, nil
-}
-
 // AskAdvice records that principal was asked about room. True the first time.
 func (s *Store) AskAdvice(ctx context.Context, principal, room string) (bool, error) {
 	tag, err := s.pool.Exec(ctx, `INSERT INTO advice_answers (room_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`, room, principal)
````

- [ ] **Step 5: One line for each repository**

````diff
--- a/internal/chat/advice.go
+++ b/internal/chat/advice.go
@@ -8,7 +8,6 @@ import (
 	"fmt"
 	"net/http"
 	"net/url"
-	"strconv"
 	"time"
 )
 
@@ -56,18 +55,6 @@ type AdviceTipAction struct {
 	Room       string `json:"room,omitempty"`
 }
 
-// AdviceDigest is GET /api/advice/digest's aggregate-only summary for one repository.
-type AdviceDigest struct {
-	Repository    string         `json:"repository"`
-	Days          int            `json:"days"`
-	Answers       map[string]int `json:"answers"`
-	TipsOffered   int            `json:"tipsOffered"`
-	TipsUsed      int            `json:"tipsUsed"`
-	TipsKept      int            `json:"tipsKept"`
-	TipsDismissed int            `json:"tipsDismissed"`
-	FixesSent     int            `json:"fixesSent"`
-}
-
 // ClaimAdviceDM asks whether user gets room's question as a private message now
 // (POST /api/rooms/{room}/advice/dm). A yes is their one message of the day, so the caller sends it. With
 // recommendations off (404) or a user the broker does not know (403) the answer is no.
@@ -135,24 +122,21 @@ func (b Broker) adviceSend(ctx context.Context, method, path, user string, in an
 	return nil
 }
 
-// AdviceDigest fetches GET /api/advice/digest?repository=<repo>&days=<days> for a repository's
-// weekly maintainer digest.
-func (b Broker) AdviceDigest(ctx context.Context, repository string, days int) (AdviceDigest, error) {
-	q := url.Values{"repository": {repository}}
-	if days > 0 {
-		q.Set("days", strconv.Itoa(days))
-	}
-	path := adviceDigestPath + "?" + q.Encode()
-	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
+// OpenSuggestions reports whether repository has a suggestion open to its maintainers
+// (GET /api/advice/digest). The broker says no more than that.
+func (b Broker) OpenSuggestions(ctx context.Context, repository string) (bool, error) {
+	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: adviceDigestPath + "?" + url.Values{"repository": {repository}}.Encode()})
 	if err != nil {
-		return AdviceDigest{}, err
+		return false, err
 	}
 	if status != http.StatusOK {
-		return AdviceDigest{}, routeError(adviceDigestPath, status, raw)
+		return false, routeError(adviceDigestPath, status, raw)
+	}
+	var out struct {
+		Open bool `json:"open"`
 	}
-	var out AdviceDigest
 	if err := json.Unmarshal(raw, &out); err != nil {
-		return AdviceDigest{}, fmt.Errorf("chat: advice digest decode: %w", err)
+		return false, fmt.Errorf("chat: advice digest decode: %w", err)
 	}
-	return out, nil
+	return out.Open, nil
 }
--- a/internal/chat/slack/advice_digest.go
+++ b/internal/chat/slack/advice_digest.go
@@ -3,9 +3,7 @@
 package slack
 
 import (
-	"cmp"
 	"context"
-	"encoding/json"
 	"fmt"
 	"maps"
 	"slices"
@@ -13,18 +11,13 @@ import (
 	"time"
 
 	"github.com/robfig/cron/v3"
-
-	"github.com/Smana/maku/internal/chat"
 )
 
-// DefaultAdviceDigestCron is the default weekly UTC schedule (Monday 09:00 UTC) when a channel
-// enables adviceDigest without specifying a cron expression.
+// DefaultAdviceDigestCron is adviceDigest's schedule when a channel names none: Monday, 09:00 UTC.
 const DefaultAdviceDigestCron = "0 9 * * 1"
 
-const adviceDigestDays = 7
-
-// AdviceDigestConfig configures an optional weekly recommendations digest for maintainers in a
-// Slack channel. Off by default until Enabled is true.
+// AdviceDigestConfig is a channel's weekly line for each of its repositories that has open suggestions. Off
+// unless Enabled.
 type AdviceDigestConfig struct {
 	Enabled      bool     `json:"enabled,omitempty" yaml:"enabled,omitempty"`
 	Cron         string   `json:"cron,omitempty" yaml:"cron,omitempty"`
@@ -32,83 +25,14 @@ type AdviceDigestConfig struct {
 }
 
 func adviceDigestRepos(ch Channel) []string {
-	if ch.AdviceDigest != nil && len(ch.AdviceDigest.Repositories) > 0 {
+	if len(ch.AdviceDigest.Repositories) > 0 {
 		return ch.AdviceDigest.Repositories
 	}
 	return ch.Repositories
 }
 
-func adviceDigestActive(d chat.AdviceDigest) bool {
-	if d.TipsOffered > 0 || d.TipsUsed > 0 || d.TipsKept > 0 || d.TipsDismissed > 0 || d.FixesSent > 0 {
-		return true
-	}
-	for _, n := range d.Answers {
-		if n > 0 {
-			return true
-		}
-	}
-	return false
-}
-
-var advicePainDisplayOrder = []struct {
-	key   string
-	label string
-}{
-	{key: "off_course", label: "off course"},
-	{key: "not_done", label: "not really done"},
-	{key: "hard_to_review", label: "hard to review"},
-	{key: "stopped", label: "stopped"},
-	{key: "other", label: "other"},
-	{key: "fine", label: "nothing wrong"},
-	{key: "closed", label: "closed"},
-}
-
-// formatAdviceDigestBlocks builds a concise aggregate-only Block Kit summary for repositories that
-// had activity in the window, skipping quiet weeks (ok == false). Never includes individual names.
-func formatAdviceDigestBlocks(digests []chat.AdviceDigest) (string, json.RawMessage, bool) {
-	var active []chat.AdviceDigest
-	for _, d := range digests {
-		if adviceDigestActive(d) {
-			active = append(active, d)
-		}
-	}
-	if len(active) == 0 {
-		return "", nil, false
-	}
-	days := cmp.Or(active[0].Days, adviceDigestDays)
-	header := fmt.Sprintf("Weekly recommendations digest (%dd)", days)
-	blocks := []kitBlock{
-		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: "*" + header + "*"}},
-	}
-	lines := []string{header + ":"}
-	for _, d := range active {
-		var painParts []string
-		for _, p := range advicePainDisplayOrder {
-			if n := d.Answers[p.key]; n > 0 {
-				painParts = append(painParts, fmt.Sprintf("%s: %d", p.label, n))
-			}
-		}
-		summaryParts := []string{}
-		if len(painParts) > 0 {
-			summaryParts = append(summaryParts, "answers ("+strings.Join(painParts, ", ")+")")
-		}
-		summaryParts = append(summaryParts, fmt.Sprintf("tips %d offered / %d used", d.TipsOffered, d.TipsUsed))
-		if d.FixesSent > 0 {
-			summaryParts = append(summaryParts, fmt.Sprintf("%d fixes sent", d.FixesSent))
-		}
-		line := fmt.Sprintf("• *%s*: %s", slackText(d.Repository), strings.Join(summaryParts, "; "))
-		lines = append(lines, line)
-		blocks = append(blocks, kitBlock{
-			Type: "section",
-			Text: &kitText{Type: "mrkdwn", Text: line},
-		})
-	}
-	raw, _ := json.Marshal(blocks)
-	return capLines(lines), raw, true
-}
-
-// runAdviceDigestTick checks every channel with adviceDigest.enabled == true against the current
-// UTC minute, deduplicating per (channel, UTC minute) in a.digestSent. Quiet weeks post nothing.
+// runAdviceDigestTick posts the line in every channel whose schedule is due this UTC minute, once per
+// minute. With nothing open, it posts nothing.
 func (a *App) runAdviceDigestTick(ctx context.Context) {
 	if a.Broker == nil || a.Slack == nil {
 		return
@@ -119,44 +43,35 @@ func (a *App) runAdviceDigestTick(ctx context.Context) {
 		if ch.AdviceDigest == nil || !ch.AdviceDigest.Enabled {
 			continue
 		}
-		expr := strings.TrimSpace(ch.AdviceDigest.Cron)
-		if expr == "" {
-			expr = DefaultAdviceDigestCron
-		}
-		sched, err := cron.ParseStandard(expr)
-		if err != nil {
-			continue
-		}
-		if !sched.Next(slotMinute.Add(-time.Minute)).UTC().Equal(slotMinute) {
+		sched, err := cron.ParseStandard(ch.AdviceDigest.Cron) // LoadConfig sets the default
+		if err != nil || !sched.Next(slotMinute.Add(-time.Minute)).UTC().Equal(slotMinute) {
 			continue
 		}
 		dedupKey := "advice\x00" + chID + "\x00" + slotMinute.Format(time.RFC3339)
 		if !a.digestSent.add(dedupKey) {
 			continue
 		}
-		repos := adviceDigestRepos(ch)
-		var digests []chat.AdviceDigest
+		var lines []string
 		failed := false
-		for _, repo := range repos {
-			d, err := a.Broker.AdviceDigest(ctx, repo, adviceDigestDays)
-			if err != nil {
-				a.log().Warn("advice digest fetch failed", "channel", chID, "repository", repo, "err", err)
+		for _, repo := range adviceDigestRepos(ch) {
+			switch open, err := a.Broker.OpenSuggestions(ctx, repo); {
+			case err != nil:
+				a.log().Warn("open suggestions unread", "channel", chID, "repository", repo, "err", err)
 				failed = true
-				break
+			case open:
+				lines = append(lines, fmt.Sprintf("*%s* has open suggestions for its maintainers. <%s/policies/%s?tab=suggestions|See them>",
+					slackText(repo), strings.TrimSuffix(a.RoomsURL, "/"), repo))
 			}
-			digests = append(digests, d)
-		}
-		if failed {
-			a.digestSent.forget(dedupKey)
-			continue
 		}
-		fallback, blocks, ok := formatAdviceDigestBlocks(digests)
-		if !ok {
-			continue
+		if len(lines) > 0 {
+			_, err := a.Slack.Post(ctx, chID, "", capLines(lines), nil)
+			if err != nil {
+				a.log().Warn("advice digest post failed", "channel", chID, "err", err)
+			}
+			failed = err != nil // a repository that was not read costs its own line only
 		}
-		if _, err := a.Slack.PostCard(ctx, chID, "", fallback, blocks, nil); err != nil {
+		if failed { // nothing was posted: the next tick of this minute tries again
 			a.digestSent.forget(dedupKey)
-			a.log().Warn("advice digest post failed", "channel", chID, "err", err)
 		}
 	}
 }
--- a/internal/chat/slack/app.go
+++ b/internal/chat/slack/app.go
@@ -108,7 +108,7 @@ type BrokerAPI interface {
 	AnswerRoomAdvice(ctx context.Context, room, user, answer string) (chat.RoomAdvice, error)
 	ActOnAdviceTip(ctx context.Context, user string, act chat.AdviceTipAction) error
 	StopAdvice(ctx context.Context, user string) error
-	AdviceDigest(ctx context.Context, repository string, days int) (chat.AdviceDigest, error)
+	OpenSuggestions(ctx context.Context, repository string) (bool, error)
 }
 
 // ReposAPI is the one read App Home and DM intake make of the broker: the repositories a chat user may
--- a/internal/chat/slack/config.go
+++ b/internal/chat/slack/config.go
@@ -122,8 +122,8 @@ type Channel struct {
 	// Upkeep subscribes this channel to scheduled routine threads, breaker alerts, and optional
 	// periodic digest scorecards without requiring interactive @factory proposal settings.
 	Upkeep *UpkeepChannel `json:"upkeep,omitempty" yaml:"upkeep,omitempty"`
-	// AdviceDigest enables an optional weekly aggregate-only recommendations digest for maintainers
-	// in this channel. Off by default (nil or enabled: false).
+	// AdviceDigest posts a weekly line for each repository that has open suggestions. Off by default (nil or
+	// enabled: false).
 	AdviceDigest *AdviceDigestConfig `json:"adviceDigest,omitempty" yaml:"adviceDigest,omitempty"`
 }
 
````

- [ ] **Step 6: Run the tests again**

```bash
go vet ./... && go test -count=1 ./internal/store ./internal/humanapi ./internal/chat/... ./internal/app/slackapp
```

Expected: every test passes.

- [ ] **Step 7: Commit**

```bash
git add internal/chat internal/humanapi internal/store
git commit -m "feat(slack)!: the weekly line links to open suggestions and counts nothing"
```

## Task 6: Documentation

`concepts/security.md` has a limit of 4,000 words, so the detail is in the Slack reference.

**Files:**
- Modify: `AGENTS.md`
- Modify: `website/content/docs/concepts/security.md`
- Modify: `website/content/docs/reference/api.md`
- Modify: `website/content/docs/reference/config.md`
- Modify: `website/content/docs/reference/slack.md`
- Modify: `website/content/docs/use/interfaces/slack.md`
- Modify: `website/content/docs/use/recommendations.md`

- [ ] **Step 1: Say what the App does, and what it may do**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -196,7 +196,7 @@ flowchart LR
 | Viewers | `internal/fanout` | LISTEN/NOTIFY hub: coalesced per-room reads, a 1 s poll while the listener is down |
 | Viewers | `internal/policy`, `internal/policy/matrix` | the §1 permission matrix; `matrix` is its Kubernetes-free leaf (Subject, Action, Allowed), re-exported by `policy` |
 | Viewers | `internal/summary` | the pure fold of a room's log into `summary/v1`, the one object the room page and `maku status` render |
-| Viewers | `internal/advice` | recommendations stage 1: pure rules judging ended tasks and choosing one tip from the embedded YAML catalogue; no model, no Kubernetes, no storage |
+| Viewers | `internal/advice` | recommendations: pure rules judging ended tasks and choosing one tip from the embedded YAML catalogue; the fixes for a problem that repeats, the counts around one, a repository's setup checks; no model, no Kubernetes, no storage |
 | Viewers | `internal/skillrec` | skill recommendations: the rules, each task's outcome as the outcome line reads it, the drafted issue and copy prompt, and Find more's one bounded model call; Kubernetes-free, pure but for the call |
 | Viewers | `internal/roomview` | the factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
 | Viewers | `internal/coordinationwire` | a coordination parent's filtered view as its JSON reads, free of the Task CRD's types: the one `FlowOf`, the read model `roomview` and the Slack adapter render (`coordinationview.Wire` converts) |
--- a/website/content/docs/concepts/security.md
+++ b/website/content/docs/concepts/security.md
@@ -185,7 +185,7 @@ With [isolated cloud capabilities]({{< relref "/docs/install/external-capabiliti
 
 ## Recommendations
 
-Three per-person tables live in the broker database: `advice_answers` (deleted with the room), `advice_tips` (deleted after 90 days idle; dismissing clears `room_id`), and `advice_prefs` (kept). Routes answer the caller only and refuse sponsored callers; nothing reaches GitHub, logs, traces or metric labels. An operator with database access can read these rows.
+A person's answers stay in the broker's database: `advice_answers` (deleted with the room), `advice_tips` (deleted after 90 days idle; dismissing clears `room_id`) and `advice_prefs` (kept). Routes answer the caller only, or a chat app [acting for a linked user]({{< relref "/docs/reference/slack.md#question-after-a-bad-task" >}}). GitHub, logs, traces and metric labels never get a name, answer or tip; a sent fix links its tasks, whose pages show who started them. An operator with database access can read these rows.
 
 ## Reporting a vulnerability
 
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -566,11 +566,12 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
 | `PUT` / `DELETE /api/subscriptions/{kind}/{id}` | Sets (`{"mode": "follow" \| "mute"}` → `200 {kind, id, mode, updatedAt}`) or deletes (`204`) the caller's explicit subscription on a readable `room` or `project` (`id` is an 8-character id). Checks target read access first; unreadable and missing targets both answer `404` |
 | `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). `GET` records `stopped` for a task that stopped before its end; absent (`404`) when `human.recommendations.enabled` is `false`. A configured chat provider's sponsored principal may call on behalf of an active linked user via `?user=<chatUser>` (enforcing `SponsoredRepositories` and Lock 3); other sponsored callers get `403` |
+| `POST /api/rooms/{id}/advice/dm` | `?user=<chatUser>`, for a configured chat provider only (`403` otherwise): whether it sends that person the task's question as a private message now. `{"ask": true, "why"}` is their one message of the day, recorded as sent. `{"ask": false}` when they had one in the last 24 hours, were already asked about this task, turned the question off or did not start the task, and when the repository is not one the provider serves or is private (Lock 3) |
 | `GET /api/advice` | Caller's tips (`{tips, repeated, ask, start}`) for the bell, the start form and `/system` switches. `repeated` is up to three `{"repository", "entry", "pain", "count", "new"}`: a problem that repeats on a repository, one of the caller's own tasks among them, that nobody has sent, fixed or dismissed. On a tip, `startLine` is its words at a start and `atStart` says the next start on its repository shows it. Returns `404` when recommendations are disabled |
-| `GET /api/advice/digest` | `?repository=<owner/name>&days=7` (`days` 1–90, default 7). Maintainer-only (write access on the repository, or a repository-scoped sponsored chat principal) aggregate counts for the window: `{"repository", "days", "answers", "tipsOffered", "tipsUsed", "tipsKept", "tipsDismissed", "fixesSent"}`. Never names or lists any individual; returns `404` when recommendations are disabled |
+| `GET /api/advice/digest` | `?repository=<owner/name>`, for a configured chat provider on a repository it serves (`403` otherwise): `{"open": <bool>}`, whether the repository has a suggestion Maku can see with nobody signed in: a sent fix still open on GitHub, a setup check, or a skill for a check that keeps failing. Never which, how many, or whose tasks; `503` when it cannot be read; `404` when recommendations are disabled |
 | `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `shown`, `kept`, `used` or `dismissed`; `dismissed` with a `repeated` entry hides that line from the caller's bell for 90 days; `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed`. Also accepts delegated `?user=<chatUser>` from a configured chat provider for allowed repositories |
 | `POST /api/advice/seen` | `204`. Marks what is in the caller's bell seen, to clear its unread dot without extending retention |
-| `PUT /api/advice/switches` | `{"ask", "start"}` → `204`. Saves the caller's two recommendation switches |
+| `PUT /api/advice/switches` | `{"ask"?, "start"?}` → `204`. Turns the caller's two recommendation switches on or off; one left out stays as it is, and leaving out both is a `400`. Also accepts delegated `?user=<chatUser>` from a configured chat provider |
 | `GET /api/advice/readiness` | `?repository=<owner/name>`. A repository's setup checks before its first finished task, for a caller who can read it (`403` otherwise): `{"findings": [{"id", "title", "detail", "source"}]}`, where `source` is the guide. The list is empty for a caller who does not maintain the repository, once a task has finished, and for 90 days after a dismissal. Shares its three rules (`no_agents_md`, `no_declared_checks`, `no_acceptance_template`) with `maku repo check`. `503` when GitHub cannot be read; `404` when `human.recommendations.enabled` is `false` |
 | `POST /api/advice/readiness/dismiss` | `{"repository": "owner/name"}` → `204`. Hides the setup checks from everyone on the repository for 90 days. Needs write access (`403` otherwise); `404` when recommendations are disabled |
 | `GET /api/advice/fixes` | `?repository=<owner/name>`. The repository's recurring-pain fixes for a caller who can read it (`403` otherwise): `{"fixes": [{"repository", "fixId", "pain", "kind", "title", "summary", "text", "source", "state", "taskCount"?, "canDismiss"?, "url"?, "sentAt"?, "mergedAt"?, "outcome"?}]}`. `state` is `open` (listed only for a caller with one of the 3+ tasks that had the pain in the last 30 days), `sent` or `merged` (listed for every reader, a merged one for 90 days). The state of a sent fix is read from GitHub on each call. `outcome` gives the counts before and after, from 30 days after the merge. Never tells who was asked, answered or sent a fix; `404` when `human.recommendations.enabled` is `false` |
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -516,7 +516,7 @@ fetch at start fails the rollout too; the `human` issuer does not: until it answ
 | `webhooks[]` | `{name, network, url, events, secretFile, repositories, generation?}`: subscribers to room events, signed as Standard Webhooks sign them (the Slack App is one). `network` is `cluster` or `internet`. A subscriber the broker disabled after repeated failures comes back when `generation` changes |
 | `install.unsafe[]` | The chart's unsafe settings (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `db_single_replica`, `db_backups_off`): the web UI shows a banner on every page while the list is non-empty. The chart writes it |
 | `human.approvalMemory` | `true` serves saved approval grants (merge policy stage 5): [the page and its API]({{< relref "/docs/reference/api.md" >}}) to humans, and `POST /v1/grants/lookup`, `/v1/grants/{id}/use` and `/v1/grants/{id}/disable` on `:8443` to the factory alone. Off by default: every path is a `404` and the factory's lookups are refused. The factory consults grants only under `policyManagement.stage: manage` (the default) |
-| `human.recommendations` | `{enabled?, disabledEntries?}`: recommendations — the optional question after an ended task that went badly, its tips from the built-in catalogue, the line at the next start, the bell and the maintainer digest (`GET /api/advice/digest`). On unless `enabled: false`. `disabledEntries` lists built-in entry ids this install omits; unknown ids fail startup. |
+| `human.recommendations` | `{enabled?, disabledEntries?}`: recommendations — the optional question after an ended task that went badly, its tips from the built-in catalogue, the line at the next start, the bell, each repository's Suggestions tab, and the question and the weekly line in Slack. On unless `enabled: false`. `disabledEntries` lists built-in entry ids this install omits; unknown ids fail startup. |
 | `human.skillRecommendations` | `{url, apiKeyFile, model?, dailyPasses?, internal?: {enabled, url, apiKeyFile}}`: enables **Find more** on a repository's Suggestions tab ([Run skills reference]({{< relref "/docs/reference/learning.md#run-skills" >}})). Absent, rule-based cards still show and `POST /api/skills/recommendations/find-more` returns `404 find_more_off`. `url` (absolute `http(s)://` gateway chat/completions base route) and `apiKeyFile` (client bearer, read at use) are required; `model` is one of `tier-light`, `tier-standard` (default) or `tier-frontier`; `dailyPasses` caps passes across all repositories per UTC day (`>= 0`, default `20`). `internal` configures the governed model route for non-public repositories: when `internal.enabled: true`, both `internal.url` and `internal.apiKeyFile` are required; without it, non-public repositories fail closed (`403 {outcome: "private"}`) before any model call |
 | `human.dashboards[]` | `{label, url}`: links the room page shows in its title strip, such as Grafana dashboards, e.g. `- {label: Room metrics, url: "https://grafana.example.com/d/agent-room/rooms?var-room={room}"}`. None by default, and the strip then shows no group. The page fills `{room}` (the room id), `{run}` (its current or last run), `{task}` (its Task, named as the room), `{created}` (when the room was created, in epoch milliseconds) and `{ended}` (when its log was sealed, in epoch milliseconds, or the literal `now` while it runs) with `encodeURIComponent`, and hides a link whose placeholder the room has no value for. `…&from={created}&to={ended}` opens a Grafana dashboard on the room's own lifetime. At most 8; `label` is 1 to 40 printable characters; `url` is an absolute `https://` URL with no userinfo, its placeholders only `{room}`, `{run}`, `{task}`, `{created}` and `{ended}` and only in the path, query or fragment. Any other `{…}`, an unmatched brace or an unknown key fails startup. Allowed in local mode too |
 | `factoryURL` | The factory's run API on the factory Service's `api` port: `https://agent-factory.agent-system.svc:8082` once the factory serves `api.tls`. The broker forwards each human's bearer token there, so an `http://` URL is refused at start unless `factoryInsecure` is `true`. The upgrade step is in [operations]({{< relref "/docs/operate/rooms.md#upgrades" >}}). It moves with the factory chart's port and its `api.listen`. Unset: `start_run` returns a manifest for the owner to apply |
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -155,7 +155,7 @@ Replies (a reply re-plans a proposal, and a filed thread answers its closed phra
 | `channels.<id>.syncTeamComments` | Optional boolean (default `true` when `feedMode != "off"`, `false` when `feedMode == "off"`): mirrors human **Team** comments bidirectionally between the Web UI (`room.team_comment` webhook and `GET /api/chat/comments/{room}/{seq}`) and non-`@maku` human replies in bound non-DM threads (`POST /api/chat/comments`). Unlinked users who reply receive one private ephemeral nudge per thread |
 | `channels.<id>.projectCards` | Optional boolean (default `true` when `feedMode != "off"`, `false` when `feedMode == "off"`): maintains one debounced (5-second) live-edited Project card in this channel for each Project whose umbrella repository this channel serves (`project.updated` webhook, `GET /api/chat/projects/{id}`, `/api/chat/project-cards`) |
 | `channels.<id>.upkeep` | Optional: `{repositories, routines?, notify?, digest?: {cron}}`. Routes upkeep routine threads, breaker alerts, and periodic scorecards to this channel. `routines` filters by routine name when non-empty; `notify` defaults to `[room.pr_opened, room.waiting_for_human, room.ended, routine.paused]` and also admits `room.merged` and `room.reverted` (`[]` disables webhook posts); `digest.cron` is a 5-field UTC cron |
-| `channels.<id>.adviceDigest` | Optional (off by default): `{enabled?, cron?, repositories?}`. When `enabled: true`, posts a weekly aggregate-only recommendations digest (`GET /api/advice/digest?repository=<repo>&days=7`) in Block Kit for repositories with activity, skipping quiet weeks. `cron` defaults to `0 9 * * 1` (Monday 09:00 UTC); `repositories` defaults to the channel's `repositories`. Never names or lists any individual |
+| `channels.<id>.adviceDigest` | Optional (off by default): `{enabled?, cron?, repositories?}`. When `enabled: true`, posts one line for each repository that has [open suggestions]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}}) (`GET /api/advice/digest`), with a link to its Suggestions tab, and nothing when there are none. `cron` is a 5-field UTC cron, `0 9 * * 1` (Monday 09:00) by default; `repositories` defaults to the channel's `repositories` |
 | `channels.<id>.approvals` | Optional, default `false`: a `forge.push` wait in that channel is drawn as [the card](#the-card), and a press on it reaches the broker. Under Socket Mode the card carries its buttons only with `allowUnsignedDecisions: true` (otherwise it is read-only and links the room page), because the broker refuses unsigned decisions unless its provider setting allows them. Off, the wait keeps the text line, and a press on a card posted while it was on is answered "approvals are not turned on in this channel" with the room link, without reaching the broker. Turning it off is the fast rollback; it is not the authority: the broker's `POST /api/chat/decisions` decides, and a broker that does not serve it (no chat provider, or a legacy install without `human.slackDecide`) answers 404, and a press then says the factory could not be reached |
 | `channels.<id>.intents` | **Deprecated (no-op):** Tier-1 natural-language LLM classification is retired. Accepted for one release cycle (`off`, `shadow`, or `on`) with a startup deprecation warning so existing configs do not fail on upgrade; filed threads stay silent unless `@maku` is mentioned or a button/modal is submitted |
 | `channels.<id>.collectReplies` | **Deprecated (no-op):** accepted for one release cycle with a startup deprecation warning; no reply samples are stored |
@@ -385,6 +385,25 @@ Channels with `upkeep` set receive scheduled routine activity without needing `@
 - **Breaker alerts:** `routine.paused` posts a channel alert naming the repository, routine, and breaker reason, with a direct link to `.github/maku/upkeep/<name>.md` on the default branch.
 - **Weekly scorecard (`upkeep.digest.cron`):** when the 5-field UTC cron matches, the App calls `<brokerURL>/api/routines/digest?window=7d` over its existing `brokerURL` connection (zero new NetworkPolicy egress) and posts `Weekly upkeep scorecard (7d):` summarizing runs, merge rate, spend, and paused state per active routine, skipping weeks where all counts are zero.
 
+### The question after a bad task {#question-after-a-bad-task}
+
+When a task that was started from Slack goes badly, the App may ask its starter
+[what went wrong]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}}) in a private message.
+
+1. The App asks the broker first (`POST /api/rooms/{id}/advice/dm?user=<chat user>`). The broker says yes
+   at most once a day per person and once per task, and records the message as sent in the same
+   transaction, so a restart of the App never sends it twice.
+2. The five answers, **Close** and **Stop asking** are buttons. A press rewrites the message with its result.
+   When the broker does not save it, the message stays as it was and the person alone reads "That was not
+   saved. Try again."
+3. **Stop asking** turns off the same switch as `/system`.
+
+**What the broker trusts.** The App names the person in `?user=`, and the broker checks the App's token, that
+person's link and that the App serves the repository. It does not check the press again: Slack's signature is
+checked where the press arrives. So whoever steals the App's token could read a linked person's question,
+answer and tip, answer for them, or turn the question off, on the repositories the App serves. None of this
+starts, approves or merges work.
+
 ## State
 
 - The thread map (`chat_threads`), inbound comment deduplication (`chat_comment_dedup`), and live Project card bindings (`chat_project_cards`) live in the broker's Postgres database (`/api/chat/threads`, `/api/chat/comments`, `/api/chat/project-cards`, scoped to the App's workspace by its principal): channel, thread, repository, author, filer, `root_message_id`, `project_id`, and the per-room state the App patches (end message, done mention, coordination marker, feed message). A thread hosts several rooms. The broker expires rows it no longer needs; the App keeps nothing on disk and needs no Kubernetes access.
--- a/website/content/docs/use/interfaces/slack.md
+++ b/website/content/docs/use/interfaces/slack.md
@@ -122,10 +122,9 @@ Answered at once, with no model, in a DM (or by DM when mentioned in a channel):
 The **Home** tab shows your link status, up to ten needs, and up to ten open rooms. An optional
 team feed posts one read-only line per DM-filed task in a shared channel without quoting your DM.
 
-When a non-routine task you started ends after rework, Maku may also send you a private DM with the
-optional **"What went wrong?"** question and one-click tip buttons (never posted to a channel and
-never sent to teammates). Maintainer channels can optionally opt into a weekly aggregate-only
-[recommendations digest]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}})
+When a task you started from Slack goes badly, the App may ask you **What went wrong?** in a private
+message, at most once a day. **Stop asking** turns that off. A channel can also get a weekly line naming its
+repositories that have [open suggestions]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}}),
 with `adviceDigest.enabled: true`.
 
 ## When Slack says no {#slack-says-no}
--- a/website/content/docs/use/recommendations.md
+++ b/website/content/docs/use/recommendations.md
@@ -97,22 +97,32 @@ Only maintainers can dismiss a suggestion. That hides it from everyone on the re
 ## Controls and storage
 
 - Turn off **After a task, ask what went wrong or suggest a tip** or **When I start a task, show a
-  tip** at the bottom of the bell panel or anytime on `/system`.
+  tip** at the bottom of the bell panel or anytime on `/system`. **Stop asking**, on the Slack message,
+  turns off the first.
 - Turn the feature off for the whole install with `human.recommendations.enabled: false`, or omit
   individual entries with `human.recommendations.disabledEntries`.
 - Answers are deleted with their room, tips 90 days after their last change (dismissing clears the
-  task reference immediately), and switches are kept. Database rows are separated by the handlers,
-  not per-user database roles: an operator with database access can read these rows.
-
-## Slack and weekly digest {#slack-and-weekly-digest}
-
-- **Private Slack DM question:** when a non-routine task ends and its starter has a linked Slack
-  account, `maku-slack` checks `GET /api/rooms/{id}/advice` and, when a rework signal fired, sends
-  a single private DM to that person alone (never a channel post, never to teammates) with the
-  signal, **What went wrong?**, and the answer buttons. Clicking an answer updates the DM in place
-  with the offered tip and **Add to my next task** / **Dismiss** buttons.
-- **Weekly maintainer digest (off by default):** enable `channels.<id>.adviceDigest.enabled: true`
-  in `maku-slack` (weekly UTC schedule `0 9 * * 1` by default) to post a concise Block Kit summary
-  from `GET /api/advice/digest?repository=<owner/name>&days=7`. The digest reports aggregate counts
-  only (answers by pain kind, tips offered/used, and fixes sent), skips quiet weeks with zero
-  activity, and never names or lists any individual.
+  task reference immediately), and switches are kept, with the time of your last Slack message. Database
+  rows are separated by the handlers, not per-user database roles: an operator with database access can
+  read these rows.
+
+## In Slack {#slack-and-weekly-digest}
+
+**The question, as a private message.** When a task you started from Slack goes badly, the App asks you
+the same question in a private message, with the same answers and the same tip.
+
+- You get at most one message a day, one per task, and none for a question you have already met on the
+  task's page. A task you started elsewhere brings no message: its question waits on its page.
+- **Stop asking** turns the question off in Slack and on the web. `/system` turns it back on.
+- Your Slack account must be linked, and a private repository's task is left out unless the install lets
+  Slack name private repositories.
+
+**A weekly line in a channel**, off by default. With `channels.<id>.adviceDigest.enabled: true`
+([reference]({{< relref "/docs/reference/slack.md" >}})), the App posts one line on Monday at 09:00 UTC for
+each repository that has something open, such as "acme/web has open suggestions for its maintainers", with
+a link to its Suggestions tab. With nothing open it posts nothing.
+
+The line never says how many, which ones, or whose tasks brought them. It counts what Maku can see with
+nobody signed in: a sent fix that is still open on GitHub, a setup check, and a skill for a check that keeps
+failing. A problem that nobody has sent yet is private, so it is left out. Routines and the other skill
+suggestions are on the tab only.
````

- [ ] **Step 2: Check**

```bash
hack/docs.sh && hack/names.sh && hack/claims.sh && hack/vocabulary.sh
```

Expected: each ends without an error.

- [ ] **Step 3: Commit**

```bash
git add AGENTS.md website/content
git commit -m "docs: the question and the weekly line in Slack"
```

## Finish

- [ ] **Step 1: The whole gate**

```bash
task check
```

Expected: exit 0.

- [ ] **Step 2: What the tests cannot show**

In a real Slack workspace: close a pull request of a task started from Slack, answer the message, and press **Stop asking** on another one. Then set the digest's cron to the next minutes and read the line. Fakes cannot show how Slack renders the two rows of buttons.

- [ ] **Step 3: Open the pull request**

Title: `feat(slack)!: one question a day, and a weekly line with no count`. Say what was checked and what was not.
