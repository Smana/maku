# Recommendations Stage 1 Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every press of the recommendations does what it says, and the numbers that decide stage 2 can be trusted.

**Architecture:** Small changes to code that exists. The broker says more (`why`, `startLine`) so the pages decide less. Tasks 1 to 4 go on #1190, tasks 5 to 8 on #1191.

**Tech Stack:** Go, Postgres with Atlas migrations, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-28-recommendations-fixes-design.md](../specs/2026-12-28-recommendations-fixes-design.md)

**How to read the diffs:** they were applied and tested in a throwaway copy of `39bb67ef` (#1191 on 28 December, 22:31), in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- One heavy command at a time: `task check`, Go suites, image builds. Always under the memory cap shown.
- Never run a command with `HOME=...` or `env -i`.
- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Links out of the app go through `outLink` (`web/src/links.ts`); `web/test/one-form.test.ts` checks it.
- Commit messages and pull request text are in English, with no co-author line.
- Logs, metrics and errors never hold a person, an answer, or a request's own text.
- Copy, exactly: "That was not saved. Try again.", "Only you see these.", "Noted.", "Add to my next task", "Nothing".


## Before you start

Another agent may be working on these branches. Ask the owner before pushing to either.

```bash
git fetch origin
gh pr view 1190 --json state,headRefOid
gh pr view 1191 --json state,headRefOid
```

| State | What to do |
|---|---|
| Both open | Tasks 1 to 4 on `feat/advice-broker`. Then merge that branch into `feat/advice-web`, and do tasks 5 to 8 there |
| #1190 merged | One new branch from `main` for the broker part. In task 2, write a **new** migration (the text is there) |

**Checkpoint after task 4, for whoever runs the plan, not for a task's implementer:**

- [ ] `systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check`. Expected: exit 0.
- [ ] With the owner's go, push to #1190 and wait for every check. Look at CodeQL alert 488: the request's `act` no longer reaches the error. If it is still open, read the path it gives before changing anything else.

## Task 1: A stopped task: the right room, and the switch

**Files:**
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/store/advice.go`
- Test: `internal/humanapi/advice_test.go`

**Interfaces:**
- Consumes: `AdviceStore`, `persistStoppedAct`
- Produces: no new name

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -264,6 +264,30 @@ func TestAStoppedTaskBringsATipAndNoQuestion(t *testing.T) {
 	}
 }
 
+func TestASecondStoppedTaskKeepsItsOwnTip(t *testing.T) {
+	f := closedUnmerged()
+	f.Phase, f.Reason = "Escalated", "budget-task"
+	st := newFakeAdvice()
+	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "smaller", Pain: "stopped", RoomID: "aaaaaaaa", State: "used"})
+	e := endedRoom(t, st, f)
+	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"smaller","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNoContent {
+		t.Fatalf("keep: %d", code)
+	}
+	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"kept":true`) {
+		t.Fatalf("a reload offers it again: %s", body)
+	}
+}
+
+func TestTheAskSwitchCoversAStoppedTask(t *testing.T) {
+	f := closedUnmerged()
+	f.Phase, f.Reason = "Escalated", "budget-task"
+	st := newFakeAdvice()
+	st.prefs["human:dev1"] = store.AdvicePrefs{Start: true}
+	if _, body := doReq(t, endedRoom(t, st, f), http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` {
+		t.Fatalf("switched off, still shown: %s", body)
+	}
+}
+
 func TestAGoodTaskBringsNothing(t *testing.T) {
 	f := closedUnmerged()
 	f.Phase = "Merged"
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 -run 'SecondStopped|AskSwitch' ./internal/humanapi
```

Expected: FAIL. "a reload offers it again" and "switched off, still shown".

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -108,16 +108,22 @@ func (s *Server) adviceOf(ctx context.Context, room *v1alpha1.Room, t advice.Tas
 	if err != nil {
 		return roomAdvice{}, err
 	}
+	prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
+	if err != nil {
+		return roomAdvice{}, err
+	}
 	var out roomAdvice
 	switch {
 	case verdict == advice.Known:
+		if !prefs.Ask {
+			return out, nil
+		}
 		// Compute stopped tips purely on read (idempotent under Ingress/Envoy retries); POST /api/advice/tips
 		// persists the row once the user keeps or dismisses it.
 		out.Answer = advice.Stopped
 	case said.Answer == "":
-		prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
-		if err != nil || !prefs.Ask {
-			return out, err
+		if !prefs.Ask {
+			return out, nil
 		}
 		if !asked {
 			first, err := s.Advice.AskAdvice(ctx, p.ID, room.Name) // ON CONFLICT DO NOTHING
@@ -290,18 +296,20 @@ func (s *Server) adviceAct(w http.ResponseWriter, r *http.Request) {
 	}
 	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
 	defer cancel()
-	done, err := s.Advice.ActOnTip(ctx, p.ID, in.Repository, in.Entry, in.Act)
+	// The room comes first: a second stopped task moves the tip to itself, or its page would offer again
+	// what the person just kept.
+	var done bool
+	var err error
+	if in.Room != "" && in.Act != "used" {
+		done, err = s.persistStoppedAct(ctx, p, in.Room, in.Repository, in.Entry, in.Act)
+	}
+	if err == nil && !done {
+		done, err = s.Advice.ActOnTip(ctx, p.ID, in.Repository, in.Entry, in.Act)
+	}
 	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-	if !done && in.Room != "" && (in.Act == "kept" || in.Act == "dismissed") {
-		done, err = s.persistStoppedAct(ctx, p, in.Room, in.Repository, in.Entry, in.Act)
-		if err != nil {
-			s.adviceDown(w, r, err)
-			return
-		}
-	}
 	if !done {
 		http.Error(w, "no such tip", http.StatusNotFound)
 		return
--- a/internal/store/advice.go
+++ b/internal/store/advice.go
@@ -149,7 +149,7 @@ func (s *Store) MarkTipsSeen(ctx context.Context, principal string) error {
 func (s *Store) ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error) {
 	set, ok := tipActs[act]
 	if !ok {
-		return false, fmt.Errorf("store: act on tip: %q is not an act", act)
+		return false, errors.New("store: act on tip: not an act")
 	}
 	// set is one of the constants above, never input.
 	tag, err := s.pool.Exec(ctx, `UPDATE advice_tips SET `+set+`, updated_at = now()
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/advice.go internal/store/advice.go internal/humanapi/advice_test.go
git commit -m "fix(broker): a stopped task keeps its own tip and follows the switch"
```

## Task 2: Say why, ask about handed-back work, accept "Nothing"

**Files:**
- Modify: `internal/advice/catalogue.go`
- Modify: `internal/advice/signal.go`
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/metrics/metrics.go`
- Modify: `internal/store/migrations/20261227214818_advice.sql`
- Test: `internal/advice/advice_test.go`
- Test: `internal/humanapi/advice_test.go`
- Test: `internal/store/advice_test.go`

**Interfaces:**
- Consumes: `advice.Task`
- Produces: `advice.Why(Task) string`, `advice.WhyClosed` and the five other constants, `advice.Fine = "fine"`, the JSON field `why` on `GET /api/rooms/{id}/advice`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/advice/advice_test.go
+++ b/internal/advice/advice_test.go
@@ -50,6 +50,7 @@ func TestAnEntryIsRefused(t *testing.T) {
 		"an unknown field":     {"line:", "extra: x\nline:"},
 		"an unknown pain":      {"not_done", "sad"},
 		"a pain with no tips":  {"not_done", "other"},
+		"nothing went wrong":   {"not_done", "fine"},
 		"an unknown condition": {"always", "sometimes"},
 		"a line too long":      {"Try this.", strings.Repeat("a", 121)},
 		"markup in a line":     {"Try this.", "Try <b>this</b>."},
@@ -82,6 +83,10 @@ func TestJudge(t *testing.T) {
 		"a person pushed commits":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(true)}}, Ask},
 		"one message to a run":          {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 1}, Nothing},
 		"two messages to one run":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 2}, Ask},
+		"handed back, not met":          {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_met"}}, Ask},
+		"handed back, checks red":       {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "ci_red", PR: pr(false)}}, Ask},
+		"handed back, review rounds":    {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "review_rounds_exhausted", PR: pr(false)}}, Ask},
+		"a conflict is nobody's fault":  {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_mergeable", PR: pr(false)}}, Nothing},
 		"stopped on its budget":         {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "budget-task", PR: pr(true)}}, Known},
 		"a routine someone had to redo": {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "routine", PR: pr(true)}}, Nothing},
 		"an adopted dependency update":  {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "adopt", PR: pr(true)}}, Nothing},
@@ -125,3 +130,20 @@ func TestChoose(t *testing.T) {
 		})
 	}
 }
+
+func TestWhyNamesTheFirstSignal(t *testing.T) {
+	pr := &envelope.PRFact{Number: 12, HumanCommits: true}
+	for want, task := range map[string]Task{
+		WhyClosed:       {Facts: envelope.TaskFacts{Phase: "Closed", PR: pr}, Steered: 3},
+		WhyReverted:     {Facts: envelope.TaskFacts{Phase: "Reverted", PR: pr}},
+		WhyHandedBack:   {Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_met"}},
+		WhyChangesAsked: {Facts: envelope.TaskFacts{Phase: "Merged", PR: pr, Runs: []envelope.RunFact{{Trigger: "human"}}}},
+		WhyHumanCommits: {Facts: envelope.TaskFacts{Phase: "Merged", PR: pr}},
+		WhySteered:      {Facts: envelope.TaskFacts{Phase: "Merged"}, Steered: 2},
+		"":              {Facts: envelope.TaskFacts{Phase: "Merged"}},
+	} {
+		if got := Why(task); got != want {
+			t.Errorf("Why = %q, want %q", got, want)
+		}
+	}
+}
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -248,6 +248,17 @@ func TestAnAnswerBringsOneTip(t *testing.T) {
 	}
 }
 
+func TestNothingWasWrongEndsTheQuestion(t *testing.T) {
+	st := newFakeAdvice()
+	e := endedRoom(t, st, closedUnmerged())
+	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"why":"closed"`) {
+		t.Fatalf("the question does not say why: %s", body)
+	}
+	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"fine"}`, header("dev1")); code != http.StatusOK || strings.Contains(body, `"tip"`) || len(st.tips) != 0 {
+		t.Fatalf("fine: %d %s", code, body)
+	}
+}
+
 func TestAStoppedTaskBringsATipAndNoQuestion(t *testing.T) {
 	f := closedUnmerged()
 	f.Phase, f.Reason = "Escalated", "budget-task"
--- a/internal/store/advice_test.go
+++ b/internal/store/advice_test.go
@@ -29,7 +29,7 @@ func TestAnswersBelongToOnePerson(t *testing.T) {
 			t.Fatalf("ask %d: first %v, %v", i, first, err)
 		}
 	}
-	for _, answer := range []string{"off_course", "not_done"} { // an answer can be changed
+	for _, answer := range []string{"off_course", "fine", "not_done"} { // an answer can be changed
 		if err := s.AnswerAdvice(ctx, "human:alice", room, answer); err != nil {
 			t.Fatal(err)
 		}
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 ./internal/advice ./internal/humanapi
```

Expected: FAIL. It does not compile: `undefined: WhyClosed`.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/advice/catalogue.go
+++ b/internal/advice/catalogue.go
@@ -25,11 +25,12 @@ const (
 	NotDone      = "not_done"
 	HardToReview = "hard_to_review"
 	Other        = "other"
+	Fine         = "fine" // nothing went wrong: the signal was
 	Stopped      = "stopped"
 )
 
 // Answers are the pains a person may give, in the order the question shows them.
-func Answers() []string { return []string{OffCourse, NotDone, HardToReview, Other} }
+func Answers() []string { return []string{OffCourse, NotDone, HardToReview, Other, Fine} }
 
 const (
 	maxLine   = 120
@@ -117,7 +118,7 @@ func (e Entry) validate() error {
 	switch {
 	case !entryID.MatchString(e.ID):
 		return fmt.Errorf("id %q is not 3 to 40 lower-case letters, digits and dashes", e.ID)
-	case e.Pain == Other || e.Pain != Stopped && !slices.Contains(Answers(), e.Pain):
+	case e.Pain == Other || e.Pain == Fine || e.Pain != Stopped && !slices.Contains(Answers(), e.Pain):
 		return fmt.Errorf("pain %q has no tips", e.Pain)
 	case conditions[e.When] == nil:
 		return fmt.Errorf("when %q is not a known condition", e.When)
--- a/internal/advice/signal.go
+++ b/internal/advice/signal.go
@@ -35,9 +35,42 @@ var writtenByNobody = []string{"routine", "schedule", "adopt", "runlore"}
 // stoppedReasons are the reasons a task ended on before it was finished.
 var stoppedReasons = []string{"budget-task", "budget-run", "stalled", "stuck", "agent_stuck"}
 
+// handedBackReasons are the reasons Maku gave a task back to a person with the work not done.
+var handedBackReasons = []string{"not_met", "ci_red", "review_rounds_exhausted"}
+
 // ended are the phases a task stays in.
 var ended = []string{"Merged", "Done", "Reverted", "Escalated", "Closed"}
 
+// Why a person is asked: the first signal that holds, as the page words it.
+const (
+	WhyClosed       = "closed"
+	WhyReverted     = "reverted"
+	WhyHandedBack   = "handed_back"
+	WhyChangesAsked = "changes_asked"
+	WhyHumanCommits = "human_commits"
+	WhySteered      = "steered"
+)
+
+// Why is the signal that someone had to redo t's work, "" when none holds.
+func Why(t Task) string {
+	f := t.Facts
+	switch {
+	case f.Phase == "Closed" && f.PR != nil:
+		return WhyClosed
+	case f.Phase == "Reverted":
+		return WhyReverted
+	case f.Phase == "Escalated" && slices.Contains(handedBackReasons, f.Reason):
+		return WhyHandedBack
+	case slices.ContainsFunc(f.Runs, func(r envelope.RunFact) bool { return r.Trigger == "human" }):
+		return WhyChangesAsked
+	case f.PR != nil && f.PR.HumanCommits:
+		return WhyHumanCommits
+	case t.Steered >= steeredRun:
+		return WhySteered
+	}
+	return ""
+}
+
 // Judge says what to do about t. A task someone stopped by hand, or that had nothing to do, is Nothing.
 func Judge(t Task) Outcome {
 	f := t.Facts
@@ -47,10 +80,7 @@ func Judge(t Task) Outcome {
 	if slices.Contains(stoppedReasons, f.Reason) {
 		return Known
 	}
-	redone := f.Phase == "Closed" && f.PR != nil || f.Phase == "Reverted" ||
-		f.PR != nil && f.PR.HumanCommits || t.Steered >= steeredRun ||
-		slices.ContainsFunc(f.Runs, func(r envelope.RunFact) bool { return r.Trigger == "human" })
-	if redone {
+	if Why(t) != "" {
 		return Ask
 	}
 	return Nothing
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -51,6 +51,7 @@ type adviceTip struct {
 
 type roomAdvice struct {
 	Ask    bool       `json:"ask"`
+	Why    string     `json:"why,omitempty"` // the signal behind the question
 	Answer string     `json:"answer,omitempty"`
 	Tip    *adviceTip `json:"tip,omitempty"`
 }
@@ -134,12 +135,12 @@ func (s *Server) adviceOf(ctx context.Context, room *v1alpha1.Room, t advice.Tas
 				s.Metrics.AdviceAsked(ctx)
 			}
 		}
-		out.Ask = true
+		out.Ask, out.Why = true, advice.Why(t)
 		return out, nil
 	default:
 		out.Answer = said.Answer
 	}
-	if out.Answer == answerClosed || out.Answer == advice.Other {
+	if out.Answer == answerClosed || out.Answer == advice.Other || out.Answer == advice.Fine {
 		return out, nil
 	}
 	tips, err := s.Advice.Tips(ctx, p.ID)
@@ -225,7 +226,7 @@ func (s *Server) roomAdviceRoute(w http.ResponseWriter, r *http.Request) {
 			http.Error(w, "not permitted", http.StatusForbidden)
 			return
 		case in.Answer != answerClosed && !slices.Contains(advice.Answers(), in.Answer):
-			http.Error(w, "answer is off_course, not_done, hard_to_review, other or closed", http.StatusBadRequest)
+			http.Error(w, "answer is off_course, not_done, hard_to_review, other, fine or closed", http.StatusBadRequest)
 			return
 		}
 		if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, in.Answer); err != nil {
--- a/internal/metrics/metrics.go
+++ b/internal/metrics/metrics.go
@@ -641,7 +641,7 @@ var (
 		"timeout": true, "invalid": true, "unavailable": true}
 	// recRules are skillrec's four rule names, a model card's included.
 	recRules      = map[string]bool{"ci_check": true, "remove_unloaded": true, "remove_worse": true, "model": true}
-	adviceAnswers = map[string]bool{advice.OffCourse: true, advice.NotDone: true, advice.HardToReview: true, advice.Other: true, "closed": true}
+	adviceAnswers = map[string]bool{advice.OffCourse: true, advice.NotDone: true, advice.HardToReview: true, advice.Other: true, advice.Fine: true, "closed": true}
 	adviceResults = map[string]bool{"offered": true, "shown": true, "kept": true, "used": true, "dismissed": true}
 )
 
--- a/internal/store/migrations/20261227214818_advice.sql
+++ b/internal/store/migrations/20261227214818_advice.sql
@@ -3,7 +3,7 @@
 CREATE TABLE advice_answers (
   room_id   text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
   principal text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
-  answer    text        NOT NULL DEFAULT '' CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'closed', 'stopped')),
+  answer    text        NOT NULL DEFAULT '' CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'fine', 'closed', 'stopped')),
   entry     text        NOT NULL DEFAULT '' CHECK (length(entry) <= 40), -- the tip this task brought
   asked_at  timestamptz NOT NULL DEFAULT now(),
   PRIMARY KEY (room_id, principal)
````

Then re-hash the migrations:

```bash
atlas migrate hash --dir file://internal/store/migrations
atlas migrate validate --dir file://internal/store/migrations
```

**If #1190 has already merged**, leave `20261227214818_advice.sql` alone. Create `internal/store/migrations/<UTC timestamp>_advice_fine.sql` with this, then run the same two commands:

```sql
-- "fine": the person says nothing was wrong, so the signal was.
ALTER TABLE advice_answers DROP CONSTRAINT advice_answers_answer_check;
ALTER TABLE advice_answers ADD CONSTRAINT advice_answers_answer_check
  CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'fine', 'closed', 'stopped'));
```

Check the database side: `TestAnswersBelongToOnePerson` now stores `fine`. This needs Docker, and was **not run** while writing the plan.

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -race -count=1 -run 'Answer|Tip|Switches' ./internal/store
```

Expected: PASS.

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/advice/catalogue.go internal/advice/signal.go internal/humanapi/advice.go internal/metrics/metrics.go internal/store/migrations/20261227214818_advice.sql internal/advice/advice_test.go internal/humanapi/advice_test.go internal/store/advice_test.go internal/store/migrations
git commit -m "feat(broker): say why the question is asked, and accept that nothing was wrong"
```

## Task 3: Every tip has words to add, and one start line

**Files:**
- Modify: `internal/advice/catalogue.go`
- Modify: `internal/advice/catalogue/20-plan-first.yaml`
- Modify: `internal/advice/catalogue/60-split.yaml`
- Modify: `internal/advice/catalogue/80-smaller.yaml`
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/maku/client.go`
- Test: `internal/advice/advice_test.go`
- Test: `internal/app/maku_start_plan_test.go`
- Test: `internal/humanapi/advice_test.go`

**Interfaces:**
- Consumes: `advice.Entry`
- Produces: an `Insert` on every entry; `startLine(pain, line string) string`; the JSON field `startLine` on every tip, which `maku.HandoffTip` prints

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/advice/advice_test.go
+++ b/internal/advice/advice_test.go
@@ -33,19 +33,19 @@ func TestTheBuiltInCatalogueIsValid(t *testing.T) {
 	if _, err := Catalogue([]string{"typo"}); err == nil {
 		t.Error("an unknown id is accepted")
 	}
-	extra := fstest.MapFS{"90-local.yaml": {Data: []byte("id: local-tip\npain: not_done\nwhen: always\nline: Check the local case.\nsource: https://example.com/local\n")}}
+	extra := fstest.MapFS{"90-local.yaml": {Data: []byte("id: local-tip\npain: not_done\nwhen: always\nline: Check the local case.\ninsert: \"Local case: \"\nsource: https://example.com/local\n")}}
 	withExtra, err := CatalogueFrom(extra, nil)
 	if err != nil || len(withExtra) != len(all)+1 {
 		t.Errorf("with overlay: %d of %d entries, %v", len(withExtra), len(all)+1, err)
 	}
-	dup := fstest.MapFS{"90-dup.yaml": {Data: []byte("id: scope\npain: off_course\nwhen: always\nline: Duplicate.\nsource: https://example.com/dup\n")}}
+	dup := fstest.MapFS{"90-dup.yaml": {Data: []byte("id: scope\npain: off_course\nwhen: always\nline: Duplicate.\ninsert: \"Again: \"\nsource: https://example.com/dup\n")}}
 	if _, err := CatalogueFrom(dup, nil); err == nil {
 		t.Error("an overlay reusing a built-in id is accepted")
 	}
 }
 
 func TestAnEntryIsRefused(t *testing.T) {
-	const good = "id: a-tip\npain: not_done\nwhen: always\nline: Try this.\nsource: https://example.com/a\n"
+	const good = "id: a-tip\npain: not_done\nwhen: always\nline: Try this.\ninsert: \"Try: \"\nsource: https://example.com/a\n"
 	for name, change := range map[string][2]string{
 		"an unknown field":     {"line:", "extra: x\nline:"},
 		"an unknown pain":      {"not_done", "sad"},
@@ -53,6 +53,7 @@ func TestAnEntryIsRefused(t *testing.T) {
 		"nothing went wrong":   {"not_done", "fine"},
 		"an unknown condition": {"always", "sometimes"},
 		"a line too long":      {"Try this.", strings.Repeat("a", 121)},
+		"no words to add":      {"insert: \"Try: \"\n", ""},
 		"markup in a line":     {"Try this.", "Try <b>this</b>."},
 		"a source not https":   {"https://", "http://"},
 	} {
--- a/internal/app/maku_start_plan_test.go
+++ b/internal/app/maku_start_plan_test.go
@@ -82,7 +82,7 @@ func TestMakuStartPrintsTipWhenPresent(t *testing.T) {
 	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
 		w.Header().Set("Content-Type", "application/json")
 		if r.Method == http.MethodPost && r.URL.Path == "/api/handoffs/p_8f3a/check" {
-			_, _ = w.Write([]byte(`{"repository":"acme/api","title":"Add retry","body":"Add retry to uploader","hash":"h1","tip":{"pain":"off_course","line":"Next time, say what to leave alone: a path or a feature."}}`))
+			_, _ = w.Write([]byte(`{"repository":"acme/api","title":"Add retry","body":"Add retry to uploader","hash":"h1","tip":{"startLine":"Last time this went off course. Say what to leave alone: a path or a feature."}}`))
 			return
 		}
 		http.NotFound(w, r)
@@ -111,7 +111,7 @@ func TestMakuStartPrintsTipWhenPresent(t *testing.T) {
 	if err := r.Run(t.Context(), []string{"start", "--plan", "p_8f3a"}); err != nil {
 		t.Fatalf("start --plan failed: %v\n%s", err, out)
 	}
-	if want := "Last time this went off course. Next time, say what to leave alone: a path or a feature."; !strings.Contains(out.String(), want) {
+	if want := "Last time this went off course. Say what to leave alone: a path or a feature."; !strings.Contains(out.String(), want) {
 		t.Fatalf("missing tip line %q in:\n%s", want, out)
 	}
 }
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -14,6 +14,7 @@ import (
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/intake"
 	"github.com/Smana/maku/internal/store"
 )
 
@@ -345,8 +346,26 @@ func TestStartTipLine(t *testing.T) {
 	if got := startTipLine(nil); got != "" {
 		t.Fatalf("nil tip: %q", got)
 	}
-	got := startTipLine(&adviceTip{Pain: advice.OffCourse, Line: "Say what to leave alone."})
-	if got != "\n\nLast time this went off course. Say what to leave alone." {
-		t.Fatalf("got %q", got)
+	s := &Server{AdviceEntries: mustCatalogue(t)}
+	got := startTipLine(s.tipView(store.Tip{Entry: "scope", Pain: advice.OffCourse, State: "open"}))
+	if want := "\n\nLast time this went off course. Say what to leave alone: a path or a feature."; got != want {
+		t.Fatalf("got %q, want %q", got, want)
+	}
+	for _, e := range s.AdviceEntries {
+		if v := s.tipView(store.Tip{Entry: e.ID, Pain: e.Pain, State: "open"}); strings.Contains(v.StartLine, "ext time") {
+			t.Errorf("%s speaks of next time at the start: %q", e.ID, v.StartLine)
+		}
+	}
+}
+
+func TestThePlanFirstTipAsksForAPlan(t *testing.T) {
+	for _, e := range mustCatalogue(t) {
+		want := ""
+		if e.ID == "plan-first" {
+			want = intake.OutcomePlanFirst
+		}
+		if got := intake.InferOutcome("Fix the login page\n" + e.Insert); got != want {
+			t.Errorf("%s: %q asks for %q, want %q", e.ID, e.Insert, got, want)
+		}
 	}
 }
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 -run 'Entry|Catalogue|StartTipLine|PlanFirstTip|MakuStart' ./internal/advice ./internal/humanapi ./internal/app
```

Expected: FAIL. `v.StartLine undefined`, an entry without words is accepted, and the terminal test misses its line.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/advice/catalogue.go
+++ b/internal/advice/catalogue.go
@@ -37,7 +37,8 @@ const (
 	maxInsert = 60
 )
 
-// Entry is one tip of the catalogue.
+// Entry is one tip of the catalogue. Insert is the words it adds to a request: without them, keeping or
+// using the tip would change nothing.
 type Entry struct {
 	ID     string `yaml:"id"`
 	Pain   string `yaml:"pain"`
@@ -124,8 +125,8 @@ func (e Entry) validate() error {
 		return fmt.Errorf("when %q is not a known condition", e.When)
 	case e.Line == "" || len([]rune(e.Line)) > maxLine || !plain(e.Line):
 		return fmt.Errorf("line is one plain line of 1 to %d characters", maxLine)
-	case len([]rune(e.Insert)) > maxInsert || !plain(e.Insert):
-		return fmt.Errorf("insert is one plain line of at most %d characters", maxInsert)
+	case e.Insert == "" || len([]rune(e.Insert)) > maxInsert || !plain(e.Insert):
+		return fmt.Errorf("insert is one plain line of 1 to %d characters", maxInsert)
 	case err != nil || u.Scheme != "https" || u.Host == "":
 		return fmt.Errorf("source %q is not an https address", e.Source)
 	}
--- a/internal/advice/catalogue/20-plan-first.yaml
+++ b/internal/advice/catalogue/20-plan-first.yaml
@@ -1,5 +1,6 @@
 id: plan-first
 pain: off_course
 when: large_change
-line: "Next time, ask for a plan first: add the plan-first label."
+line: "Next time, ask for a plan first."
+insert: "Plan first."
 source: https://maku.build/docs/use/workflow/writing-a-good-task/
--- a/internal/advice/catalogue/60-split.yaml
+++ b/internal/advice/catalogue/60-split.yaml
@@ -2,4 +2,5 @@ id: split
 pain: hard_to_review
 when: large_change
 line: "Next time, hand over one part at a time."
+insert: "Only this part: "
 source: https://arxiv.org/abs/2611.10058
--- a/internal/advice/catalogue/80-smaller.yaml
+++ b/internal/advice/catalogue/80-smaller.yaml
@@ -2,4 +2,5 @@ id: smaller
 pain: stopped
 when: always
 line: "Next time, narrow it: one file or one behaviour."
+insert: "Only change: "
 source: https://maku.build/docs/use/workflow/writing-a-good-task/
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -40,7 +40,8 @@ type adviceTip struct {
 	Entry      string    `json:"entry"`
 	Pain       string    `json:"pain"`
 	Line       string    `json:"line"`
-	Insert     string    `json:"insert,omitempty"`
+	StartLine  string    `json:"startLine"` // the same advice, as the next start says it
+	Insert     string    `json:"insert"`
 	Source     string    `json:"source"`
 	Room       string    `json:"room,omitempty"`
 	State      string    `json:"state"`
@@ -197,7 +198,7 @@ func (s *Server) tipView(t store.Tip) *adviceTip {
 		return nil
 	}
 	e := s.AdviceEntries[i]
-	return &adviceTip{Repository: t.Repository, Entry: t.Entry, Pain: t.Pain, Line: e.Line, Insert: e.Insert, Source: e.Source,
+	return &adviceTip{Repository: t.Repository, Entry: t.Entry, Pain: t.Pain, Line: e.Line, StartLine: startLine(t.Pain, e.Line), Insert: e.Insert, Source: e.Source,
 		Room: t.RoomID, State: t.State, Kept: t.Kept, New: t.State == "open" && !t.Seen, At: t.UpdatedAt}
 }
 
@@ -441,19 +442,25 @@ func (s *Server) startTip(ctx context.Context, p authn.Principal, repository str
 	return nil
 }
 
+var painWords = map[string]string{
+	advice.OffCourse:    "went off course",
+	advice.NotDone:      "was not really done",
+	advice.HardToReview: "was hard to review",
+	advice.Stopped:      "stopped before the end",
+}
+
+// startLine is an entry's line at the next start: that is now, so "Next time, " goes.
+func startLine(pain, line string) string {
+	if rest, ok := strings.CutPrefix(line, "Next time, "); ok && rest != "" {
+		line = strings.ToUpper(rest[:1]) + rest[1:]
+	}
+	return "Last time this " + painWords[pain] + ". " + line
+}
+
 // startTipLine formats a tip for the MCP start form message, or "" without one.
 func startTipLine(t *adviceTip) string {
 	if t == nil {
 		return ""
 	}
-	words := map[string]string{
-		advice.OffCourse:    "went off course",
-		advice.NotDone:      "was not really done",
-		advice.HardToReview: "was hard to review",
-		advice.Stopped:      "stopped before the end",
-	}[t.Pain]
-	if words == "" {
-		return ""
-	}
-	return "\n\nLast time this " + words + ". " + t.Line
+	return "\n\n" + t.StartLine
 }
--- a/internal/maku/client.go
+++ b/internal/maku/client.go
@@ -998,8 +998,7 @@ type HandoffResponse struct {
 	Project *HandoffProject `json:"project,omitempty"`
 	// Tip is one thing to try, from the last task that went badly on this repository.
 	Tip *struct {
-		Pain string `json:"pain"`
-		Line string `json:"line"`
+		StartLine string `json:"startLine"`
 	} `json:"tip,omitempty"`
 }
 
@@ -1042,8 +1041,7 @@ type HandoffCheckResponse struct {
 	Project *HandoffProject `json:"project,omitempty"`
 	// Tip is one thing to try, from the last task that went badly on this repository.
 	Tip *struct {
-		Pain string `json:"pain"`
-		Line string `json:"line"`
+		StartLine string `json:"startLine"`
 	} `json:"tip,omitempty"`
 }
 
@@ -1162,19 +1160,12 @@ func (c Client) HandoffStart(ctx context.Context, id string, req HandoffStartReq
 	return out, err
 }
 
-var painWords = map[string]string{
-	"off_course":     "went off course",
-	"not_done":       "was not really done",
-	"hard_to_review": "was hard to review",
-	"stopped":        "stopped before the end",
-}
-
 // HandoffTip is the tip's one line for a terminal or a form, "" without one.
 func HandoffTip(checked HandoffCheckResponse) string {
-	if checked.Tip == nil || painWords[checked.Tip.Pain] == "" {
+	if checked.Tip == nil {
 		return ""
 	}
-	return fmt.Sprintf("Last time this %s. %s", painWords[checked.Tip.Pain], SafeText(checked.Tip.Line))
+	return SafeText(checked.Tip.StartLine)
 }
 
 // HandoffCard builds the workflow card for a checked handoff response.
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/advice/catalogue.go internal/advice/catalogue/20-plan-first.yaml internal/advice/catalogue/60-split.yaml internal/advice/catalogue/80-smaller.yaml internal/humanapi/advice.go internal/maku/client.go internal/advice/advice_test.go internal/app/maku_start_plan_test.go internal/humanapi/advice_test.go
git commit -m "fix(broker): every tip has words to add, and the start line no longer speaks of next time"
```

## Task 4: The page can show the tip before a plan

**Files:**
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/store/advice.go`
- Test: `internal/humanapi/advice_test.go`

**Interfaces:**
- Consumes: `store.Tip.AtStart`, `AdvicePrefs.Start`
- Produces: the JSON field `atStart` on the tips of `GET /api/advice`; the act `shown` on `POST /api/advice/tips`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -342,6 +342,27 @@ func TestTheNextStartShowsTheTipOnce(t *testing.T) {
 	}
 }
 
+func TestThePageShowsTheTipBeforeAPlan(t *testing.T) {
+	st := newFakeAdvice()
+	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID, State: "open", Fresh: true})
+	e := endedRoom(t, st, closedUnmerged())
+	due := func(want bool) {
+		t.Helper()
+		code, body := doReq(t, e, http.MethodGet, "/api/advice", "", header("dev1"))
+		if code != http.StatusOK || strings.Contains(body, `"atStart":true`) != want {
+			t.Fatalf("due at the start, want %v: %d %s", want, code, body)
+		}
+	}
+	due(true)
+	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", store.AdvicePrefs{Ask: true})
+	due(false)
+	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", store.AdvicePrefs{Ask: true, Start: true})
+	if code, body := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"shown"}`, header("dev1")); code != http.StatusNoContent {
+		t.Fatalf("shown: %d %s", code, body)
+	}
+	due(false)
+}
+
 func TestStartTipLine(t *testing.T) {
 	if got := startTipLine(nil); got != "" {
 		t.Fatalf("nil tip: %q", got)
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 -run 'BeforeAPlan' ./internal/humanapi
```

Expected: FAIL. "due at the start, want true".

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -47,6 +47,7 @@ type adviceTip struct {
 	State      string    `json:"state"`
 	Kept       bool      `json:"kept"`
 	New        bool      `json:"new"`
+	AtStart    bool      `json:"atStart"` // the next start on the repository shows it
 	At         time.Time `json:"at"`
 }
 
@@ -271,6 +272,7 @@ func (s *Server) adviceList(w http.ResponseWriter, r *http.Request) {
 	}{Tips: []*adviceTip{}, Ask: prefs.Ask, Start: prefs.Start}
 	for _, t := range tips {
 		if v := s.tipView(t); v != nil {
+			v.AtStart = prefs.Start && t.AtStart()
 			out.Tips = append(out.Tips, v)
 		}
 	}
@@ -292,8 +294,8 @@ func (s *Server) adviceAct(w http.ResponseWriter, r *http.Request) {
 	if !adviceBody(w, r, &in) {
 		return
 	}
-	if !slices.Contains([]string{"kept", "used", "dismissed"}, in.Act) || len(in.Repository) > 140 || len(in.Entry) > 40 || len(in.Room) > 8 {
-		http.Error(w, "act is kept, used or dismissed", http.StatusBadRequest)
+	if !slices.Contains([]string{"shown", "kept", "used", "dismissed"}, in.Act) || len(in.Repository) > 140 || len(in.Entry) > 40 || len(in.Room) > 8 {
+		http.Error(w, "act is shown, kept, used or dismissed", http.StatusBadRequest)
 		return
 	}
 	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
@@ -302,7 +304,7 @@ func (s *Server) adviceAct(w http.ResponseWriter, r *http.Request) {
 	// what the person just kept.
 	var done bool
 	var err error
-	if in.Room != "" && in.Act != "used" {
+	if in.Room != "" && (in.Act == "kept" || in.Act == "dismissed") {
 		done, err = s.persistStoppedAct(ctx, p, in.Room, in.Repository, in.Entry, in.Act)
 	}
 	if err == nil && !done {
--- a/internal/store/advice.go
+++ b/internal/store/advice.go
@@ -128,7 +128,7 @@ func (s *Store) Tips(ctx context.Context, principal string) ([]Tip, error) {
 	return out, nil
 }
 
-// tipActs is what each act writes. "shown" clears kept too so a kept tip without insert never repeats forever.
+// tipActs is what each act writes. "shown" clears kept too, so a kept tip is not shown at every start.
 var tipActs = map[string]string{
 	"shown":     `fresh = false, kept = false, shown = shown + 1`,
 	"kept":      `kept = true, state = 'open'`,
````

Update the reference pages:

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -565,9 +565,9 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /api/projects` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read, one [row](#get-apiprojects) each; `?closed=1` adds the closed ones. Registered while `human.projects.enabled` is on; off, `404` |
 | `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
 | `PUT` / `DELETE /api/subscriptions/{kind}/{id}` | Sets (`{"mode": "follow" \| "mute"}` → `200 {kind, id, mode, updatedAt}`) or deletes (`204`) the caller's explicit subscription on a readable `room` or `project` (`id` is an 8-character id). Checks target read access first; unreadable and missing targets both answer `404` |
-| `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "answer"?, "tip"?}`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other` or `closed`). Read-only for `stopped` tasks; absent (`404`) when `human.recommendations.enabled` is `false`. Sponsored callers get `403` |
-| `GET /api/advice` | Caller's tips (`{tips, ask, start}`) for the bell and `/system` switches. Returns `404` when recommendations are disabled |
-| `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `kept`, `used` or `dismissed`; `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed` |
+| `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). Read-only for `stopped` tasks; absent (`404`) when `human.recommendations.enabled` is `false`. Sponsored callers get `403` |
+| `GET /api/advice` | Caller's tips (`{tips, ask, start}`) for the bell, the start form and `/system` switches. On a tip, `startLine` is its words at a start and `atStart` says the next start on its repository shows it. Returns `404` when recommendations are disabled |
+| `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `shown`, `kept`, `used` or `dismissed`; `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed` |
 | `POST /api/advice/seen` | `204`. Marks the caller's open tips seen to clear the bell's unread dot without extending retention |
 | `PUT /api/advice/switches` | `{"ask", "start"}` → `204`. Saves the caller's two recommendation switches |
 | `GET /v1/ws?room=<id>` | The live room, over WebSocket |
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -79,7 +79,7 @@ Prometheus metric series exported by the broker, its MCP servers, the Slack adap
 | `maku_rooms_skill_recommendation_passes_total` | counter | `outcome` | **Find more** skill recommendation passes (`ok`, `empty`, `rate_limited`, `private`, `timeout`, `invalid`, `unavailable`, `other`). No repository or model text label |
 | `maku_rooms_skill_recommendation_tokens_total` | counter | `kind` | **Find more** model tokens spent (`prompt`, `completion`), recorded only when positive |
 | `maku_rooms_advice_questions_total` | counter | — | Stage-1 recommendations questions asked for ended tasks. No repository or person label |
-| `maku_rooms_advice_answers_total` | counter | `answer` | Stage-1 recommendations answers (`off_course`, `not_done`, `hard_to_review`, `other`, `closed`). No repository or person label |
+| `maku_rooms_advice_answers_total` | counter | `answer` | Stage-1 recommendations answers (`off_course`, `not_done`, `hard_to_review`, `other`, `fine`, `closed`). No repository or person label |
 | `maku_rooms_advice_tips_total` | counter | `entry`, `result` | Stage-1 recommendations tips by catalogue entry id (`other` outside the built-in set) and result (`offered`, `shown`, `kept`, `used`, `dismissed`). No repository or person label |
 
 
````

```bash
bash hack/docs.sh
```

Expected: exit 0.

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/advice.go internal/store/advice.go internal/humanapi/advice_test.go website/content/docs/reference/api.md website/content/docs/reference/metrics.md
git commit -m "feat(broker): the page can show a tip before it plans"
```

## Task 5: The start form

**Files:**
- Modify: `web/src/advice-api.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/newtask.ts`
- Test: `web/test/newtask.test.ts`

**Interfaces:**
- Consumes: `startLine` from task 3; `atStart` and `shown` from task 4
- Produces: `tipLine(tip, add, gone, get)`; in `advice-api.ts`: `keptLine(t)`, `failed`, `tipsChanged`, used by tasks 6 and 7

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -669,7 +669,7 @@ describe("recommendations tip line", () => {
   }
 
   it("the plan shows the tip, and Add completes the request", async () => {
-    const { form, calls } = await plannedWithTip({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.", insert: "Leave alone: " });
+    const { form, calls } = await plannedWithTip({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.", startLine: "Last time this went off course. Say what to leave alone: a path or a feature.", insert: "Leave alone: " });
     expect(form.querySelector(".new-task-tip")!.textContent).toContain("Last time this went off course.");
     form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
     const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
@@ -678,6 +678,93 @@ describe("recommendations tip line", () => {
     expect(calls.at(-1)!.body).toMatchObject({ act: "used", entry: "scope" });
   });
 
+  const scope = { repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone.", startLine: "Last time this went off course. Say what to leave alone.", insert: "Leave alone: " };
+
+  it("Add makes the plan stale, and the form says to plan again", async () => {
+    const { form } = await plannedWithTip(scope);
+    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
+    expect(form.querySelector<HTMLElement>("#new-task-stale")!.hidden).toBe(false);
+    expect(form.querySelector<HTMLButtonElement>("[data-act=start-task]")!.disabled).toBe(true);
+  });
+
+  it("another check of the same plan keeps the tip", async () => {
+    let checks = 0;
+    const get = vi.fn(async (url: string) => {
+      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
+      if (url.endsWith("/check")) return jsonResp({ id: "h1", hash: `x${++checks}`, canStart: true, linked: true, repository: "acme/web", title: "fix", body: "b", ...(checks === 1 ? { tip: scope } : {}) });
+      return jsonResp({ enabled: false, lessons: [] });
+    });
+    const form = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
+    document.body.replaceChildren(form);
+    form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value = "Fix login";
+    form.querySelector("form")!.requestSubmit();
+    await vi.waitFor(() => expect(form.querySelector(".new-task-tip")).not.toBeNull());
+    form.querySelector<HTMLInputElement>("[name=planFirst]")!.click();
+    await vi.waitFor(() => expect(checks).toBe(2));
+    await settle();
+    expect(form.querySelector(".new-task-tip")).not.toBeNull();
+  });
+
+  it("hiding the tip dismisses nothing", async () => {
+    const { form, calls } = await plannedWithTip(scope);
+    form.querySelector<HTMLButtonElement>("[data-act=tip-hide]")!.click();
+    expect(form.querySelector(".new-task-tip")).toBeNull();
+    expect(calls.filter((c) => c.url === "/api/advice/tips")).toHaveLength(0);
+  });
+
+  const dueTip = { ...scope, state: "open", kept: false, new: true, atStart: true };
+  const due = (over: object = {}) => ({ ask: true, start: true, tips: [{ ...dueTip, ...over }] });
+  const acts = (calls: { url: string; body: unknown }[]) => calls.filter((c) => c.url === "/api/advice/tips").map((c) => (c.body as { act: string }).act);
+  const choose = (form: HTMLElement, name: string) => {
+    const repo = form.querySelector<HTMLSelectElement>("select[name=repository]")!;
+    repo.value = name;
+    repo.dispatchEvent(new Event("change"));
+  };
+
+  it("choosing the repository shows its tip before any plan, and counts it once", async () => {
+    const { form, calls } = await opened({ advice: due(), repos: ["acme/api", "acme/web"] });
+    expect(form.querySelector(".new-task-tip")).toBeNull();
+    choose(form, "acme/web");
+    expect(form.querySelector(".new-task-tip")!.textContent).toContain(scope.startLine);
+    choose(form, "acme/api");
+    expect(form.querySelector(".new-task-tip")).toBeNull();
+    choose(form, "acme/web");
+    expect(form.querySelector(".new-task-tip")).not.toBeNull();
+    expect(acts(calls)).toEqual(["shown"]);
+  });
+
+  it("Add before Plan completes the request, and that plan can start", async () => {
+    const { form, calls } = await opened({ draft: "Fix login", advice: due() });
+    choose(form, "acme/web");
+    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
+    expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix login\nLeave alone: ");
+    expect(form.querySelector(".new-task-tip")).toBeNull();
+    form.querySelector("form")!.requestSubmit();
+    await vi.waitFor(() => expect(form.querySelector<HTMLButtonElement>("[data-act=start-task]")!.disabled).toBe(false));
+    expect(acts(calls)).toEqual(["shown", "used"]);
+  });
+
+  it("a hidden tip, or one planned without, does not come back", async () => {
+    for (const end of ["[data-act=tip-hide]", "[data-act=plan-task]"]) {
+      const { form, calls } = await opened({ draft: "Fix login", advice: due(), repos: ["acme/api", "acme/web"] });
+      choose(form, "acme/web");
+      form.querySelector<HTMLButtonElement>(end)!.click();
+      expect(form.querySelector(".new-task-tip")).toBeNull();
+      await settle();
+      choose(form, "acme/api");
+      choose(form, "acme/web");
+      expect(form.querySelector(".new-task-tip")).toBeNull();
+      expect(acts(calls)).toEqual(["shown"]);
+    }
+  });
+
+  it("a tip that is not due shows nothing", async () => {
+    const { form, calls } = await opened({ advice: due({ atStart: false }) });
+    choose(form, "acme/web");
+    expect(form.querySelector(".new-task-tip")).toBeNull();
+    expect(acts(calls)).toEqual([]);
+  });
+
   it("no tip, no line", async () => {
     const { form } = await plannedWithTip();
     expect(form.querySelector(".new-task-tip")).toBeNull();
@@ -720,8 +807,11 @@ describe("recommendations tip line", () => {
   it("a draft is never overwritten by a kept tip", async () => {
     const { form } = await opened({
       draft: "Fix the footer",
-      advice: { ask: true, start: true, tips: [{ repository: "acme/web", entry: "scope", insert: "Leave alone: ", state: "open", kept: true }] },
+      advice: { ask: true, start: true, tips: [{ ...dueTip, kept: true }] },
     });
     expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix the footer");
+    choose(form, "acme/web");
+    expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix the footer");
+    expect(form.querySelector(".new-task-tip")!.textContent).toContain(scope.startLine);
   });
 });
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/newtask.test.ts
```

Expected: FAIL. Seven tests, among them the tip before any plan, the stale plan and hiding.

- [ ] **Step 3: Make them pass**

````diff
--- a/web/src/advice-api.ts
+++ b/web/src/advice-api.ts
@@ -5,10 +5,10 @@
 import { api } from "./api";
 
 export interface Tip {
-  repository: string; entry: string; pain: string; line: string; insert?: string; source: string;
-  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; at: string;
+  repository: string; entry: string; pain: string; line: string; startLine: string; insert: string; source: string;
+  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; atStart?: boolean; at: string;
 }
-export interface RoomAdvice { ask: boolean; answer?: string; tip?: Tip }
+export interface RoomAdvice { ask: boolean; why?: string; answer?: string; tip?: Tip }
 export interface Advice { tips: Tip[]; ask: boolean; start: boolean }
 
 const send = (method: string, body: unknown): RequestInit =>
@@ -22,11 +22,16 @@ async function done(r: Response): Promise<void> {
   if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
 }
 
+export const keptLine = (t: Tip) => `It will be in your next request on ${t.repository}.`;
+export const failed = "That was not saved. Try again.";
+// tipsChanged tells the bell a tip came or went on this page.
+export const tipsChanged = "maku:tips";
+
 const roomPath = (id: string) => `/api/rooms/${encodeURIComponent(id)}/advice`;
 export const fetchRoomAdvice = async (id: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), {}, get));
 export const answerRoom = async (id: string, answer: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), send("POST", { answer }), get));
 export const fetchAdvice = async (get: typeof fetch) => read<Advice>(await api("/api/advice", {}, get));
-export const actOnTip = async (t: Pick<Tip, "repository" | "entry" | "room">, act: "kept" | "used" | "dismissed", get: typeof fetch) =>
+export const actOnTip = async (t: Pick<Tip, "repository" | "entry" | "room">, act: "shown" | "kept" | "used" | "dismissed", get: typeof fetch) =>
   done(await api("/api/advice/tips", send("POST", { repository: t.repository, entry: t.entry, act, ...(t.room ? { room: t.room } : {}) }), get));
 export const markTipsSeen = async (get: typeof fetch) => done(await api("/api/advice/seen", { method: "POST" }, get));
 export const setSwitches = async (v: { ask: boolean; start: boolean }, get: typeof fetch) => done(await api("/api/advice/switches", send("PUT", v), get));
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2811,6 +2811,7 @@ button.secondary:hover { color: var(--foreground); }
 .advice-text { flex: 1 1 16rem; }
 .advice-change { background: none; border: 0; padding: 0; color: var(--muted-foreground); text-decoration: underline; cursor: pointer; font-size: var(--text-small); }
 .new-task-tip { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-top: var(--space-2); }
+.new-task-due:empty { display: none; }
 .bell { position: relative; display: inline-flex; align-items: center; }
 .bell[hidden] { display: none; }
 .bell > button[data-act="bell"] { position: relative; display: inline-flex; align-items: center; justify-content: center; }
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -16,21 +16,19 @@ import { icon } from "./icons";
 import { fetchInstall } from "./install-banner";
 import { uniqueRepositories } from "./repository";
 
-const PAINS: Record<string, string> = {
-  off_course: "went off course",
-  not_done: "was not really done",
-  hard_to_review: "was hard to review",
-  stopped: "stopped before the end",
-};
-
-// tipLine is one thing to try, from the last task that went badly on this repository.
-function tipLine(tip: Tip, add: (insert: string) => void, get: typeof fetch): HTMLElement {
+// tipLine is one thing to try, from the last task that went badly on this repository. gone runs once the
+// person has answered it. Hiding it says nothing about the tip: it stays in the bell.
+function tipLine(tip: Tip, add: (insert: string) => void, gone: () => void, get: typeof fetch): HTMLElement {
   const line = el("p", { className: "hint new-task-tip" });
-  line.append(`Last time this ${PAINS[tip.pain] ?? "went badly"}. ${tip.line} `);
-  const act = (what: "used" | "dismissed") => { line.remove(); void actOnTip(tip, what, get).catch(() => {}); };
-  if (tip.insert) line.append(button("Add", "tip-add", () => { act("used"); add(tip.insert!); }));
-  const close = button("", "tip-dismiss", () => act("dismissed"));
-  close.setAttribute("aria-label", "Dismiss the tip");
+  line.append(`${tip.startLine} `);
+  const end = () => { line.remove(); gone(); };
+  line.append(button("Add", "tip-add", () => {
+    end();
+    void actOnTip(tip, "used", get).catch(() => {});
+    add(tip.insert);
+  }));
+  const close = button("", "tip-hide", end);
+  close.setAttribute("aria-label", "Hide the tip");
   close.append(icon("x"));
   line.append(close);
   return line;
@@ -368,8 +366,10 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
 
   const controlsRow = el("div", { className: "new-task-row" });
   controlsRow.append(labelled("Repository", repository), planBtn);
+  const dueSlot = el("div", { className: "new-task-due" });
+  dueSlot.setAttribute("role", "status");
   form.append(labelled("What should change?", text, "field new-task-text"), controlsRow,
-    el("p", { className: "hint", textContent: "You review the issue before anything runs." }));
+    el("p", { className: "hint", textContent: "You review the issue before anything runs." }), dueSlot);
 
   const notice = el("p", { className: "notice" });
   notice.setAttribute("role", "status");
@@ -415,39 +415,61 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     text.value = base ? `${base}\n${insert}` : insert;
     text.focus();
     text.setSelectionRange(text.value.length, text.value.length);
+    text.dispatchEvent(new Event("input")); // the plan is now of another request, and says so
   };
-  let keptTips: Tip[] = [];
+  // With the repository on Auto, only the first check of a plan brings the tip: another check keeps it.
+  let planTip: { plan: string; tip: Tip } | undefined;
+  let tips: Tip[] = [];
   let appliedTip: Tip | undefined;
   let tipsLoaded = false;
   const canPrefill = () => !text.value || (!!appliedTip && text.value === appliedTip.insert);
   const syncKeptTip = () => {
     if (!canPrefill()) return;
     const repo = repository.value.toLowerCase();
-    const match = repo ? keptTips.find((t) => t.repository.toLowerCase() === repo && t.insert) : undefined;
+    const match = repo ? tips.find((t) => t.kept && t.repository.toLowerCase() === repo) : undefined;
     if (match) {
       appliedTip = match;
-      text.value = match.insert!;
+      text.value = match.insert;
     } else if (appliedTip) {
       text.value = "";
       appliedTip = undefined;
     }
   };
-  const loadKeptTips = () => {
-    if (tipsLoaded || text.value) return;
+  // showDue shows the chosen repository's tip before Plan: adding its words then costs no second plan. Once
+  // answered, hidden or planned without, it is not due again.
+  let due: Tip | undefined;
+  const reported = new Set<Tip>();
+  const endDue = () => {
+    if (due) due.atStart = false;
+    due = undefined;
+    dueSlot.replaceChildren();
+  };
+  const showDue = () => {
+    const repo = repository.value.toLowerCase();
+    const mine = tips.filter((t) => t.atStart && t.repository.toLowerCase() === repo);
+    due = appliedTip || busy || currentId || plan ? undefined : mine.find((t) => t.kept) ?? mine[0];
+    dueSlot.replaceChildren();
+    if (!due) return;
+    if (!reported.has(due)) void actOnTip(due, "shown", get).catch(() => {});
+    reported.add(due);
+    dueSlot.append(tipLine(due, complete, () => { endDue(); planBtn.focus(); }, get));
+  };
+  const syncTips = () => { syncKeptTip(); showDue(); };
+  const loadTips = () => {
+    if (tipsLoaded) return;
     tipsLoaded = true;
     void fetchInstall(get).then(async (info) => {
-      if (!info?.capabilities?.recommendations || !canPrefill()) return;
-      const res = await fetchAdvice(get);
-      keptTips = res.tips.filter((t) => t.kept && t.insert);
-      syncKeptTip();
+      if (!info?.capabilities?.recommendations) return;
+      tips = (await fetchAdvice(get)).tips.filter((t) => t.state === "open");
+      syncTips();
     }).catch(() => {});
   };
   text.addEventListener("input", () => {
-    if (appliedTip && appliedTip.insert && !text.value.includes(appliedTip.insert)) appliedTip = undefined;
+    if (appliedTip && !text.value.includes(appliedTip.insert)) appliedTip = undefined;
     keep();
     checkStale();
   });
-  repository.addEventListener("change", () => { syncKeptTip(); keep(); checkStale(); });
+  repository.addEventListener("change", () => { syncTips(); keep(); checkStale(); });
   // What a press brought takes the focus, unless the reader went back to writing or on to something else.
   const focusOn = (e: HTMLElement) => {
     const at = document.activeElement;
@@ -484,7 +506,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
   form.insertBefore(projectLine, controlsRow);
   let unread = ""; // the kept draft's plan, until the form opens
   projectHooks.set(root, { set: setProject, say: showNotice, restore: () => {
-    loadKeptTips();
+    loadTips();
     if (!unread) return;
     currentId = unread;
     unread = "";
@@ -543,7 +565,8 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     preview.hidden = false;
     const head = el("h3", { className: "new-task-plan-title", textContent: "The plan", tabIndex: -1 });
     const kids: HTMLElement[] = [head, renderPlanCard(checked)];
-    if (checked.tip) kids.push(tipLine(checked.tip, complete, get));
+    if (checked.tip) planTip = { plan: checked.id, tip: checked.tip };
+    if (planTip?.plan === checked.id) kids.push(tipLine(planTip.tip, complete, () => { planTip = undefined; planBtn.focus(); }, get));
     const issue = checked.plan?.issues?.[0];
     const repoName = checked.repository || checked.plan?.repository;
     const multiSlices = checked.wholePlans && (checked.issues?.length ?? 0) > 1 ? checked.issues! : null;
@@ -789,8 +812,10 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     plan = unread = "";
     asked = request();
     keep(); // the text may have come without an input event
-    const usedTip = appliedTip?.insert && text.value.includes(appliedTip.insert) ? appliedTip : undefined;
+    const usedTip = appliedTip && text.value.includes(appliedTip.insert) ? appliedTip : undefined;
+    if (usedTip) usedTip.kept = usedTip.atStart = false;
     appliedTip = undefined;
+    endDue();
     void waiting(planBtn, "Planning…", async () => {
       if (usedTip) await actOnTip(usedTip, "used", get).catch(() => {});
       await continueHandoff(payload);
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/advice-api.ts web/src/app.css web/src/newtask.ts web/test/newtask.test.ts
git commit -m "fix(web): the tip comes before the plan, and hiding it dismisses nothing"
```

## Task 6: The line in the room

**Files:**
- Modify: `web/src/advice.ts`
- Test: `web/test/advice.test.ts`

**Interfaces:**
- Consumes: `why` from task 2; `keptLine`, `failed`, `tipsChanged` from task 5
- Produces: the `maku:tips` event on `document` after each press

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/advice.test.ts
+++ b/web/test/advice.test.ts
@@ -87,3 +87,46 @@ test("a broker that fails shows nothing", async () => {
   await settle();
   expect(a.el.hidden).toBe(true);
 });
+
+test("the question says which signal it comes from", async () => {
+  const { a } = page({ ask: true, why: "closed" });
+  await settle();
+  expect(a.el.textContent).toContain("The pull request was closed without merging. What went wrong?");
+});
+
+test("a failure keeps the line and says so", async () => {
+  const get = (async (_: string, init?: RequestInit) => init?.method === "POST" ? new Response("no", { status: 503 }) : json({ ask: true })) as typeof fetch;
+  const a = mountAdvice("k3f7a2qz", get);
+  document.body.replaceChildren(a.el);
+  a.load();
+  await settle();
+  press("Off course");
+  await settle();
+  expect(a.el.hidden).toBe(false);
+  expect(a.el.textContent).toContain("That was not saved. Try again.");
+  expect(a.el.querySelector<HTMLButtonElement>("[data-act=advice-answer]")!.disabled).toBe(false);
+});
+
+test("an answer with no tip left is acknowledged, and can be changed", async () => {
+  const { a } = page({ ask: true }, { ask: false, answer: "not_done" });
+  await settle();
+  press("Not really done");
+  await settle();
+  expect(a.el.textContent).toContain("Noted.");
+  press("Change");
+  expect(a.el.textContent).toContain("What went wrong?");
+});
+
+test("the focus stays in the line after an answer", async () => {
+  const { a } = page({ ask: true });
+  await settle();
+  press("Off course");
+  await settle();
+  expect(document.activeElement).toBe(a.el);
+});
+
+test("the tip links its source", async () => {
+  const { a } = page({ ask: false, answer: "off_course", tip });
+  await settle();
+  expect(a.el.querySelector("a")!.getAttribute("href")).toBe(tip.source);
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/advice.test.ts
```

Expected: FAIL. Five tests.

- [ ] **Step 3: Make them pass**

````diff
--- a/web/src/advice.ts
+++ b/web/src/advice.ts
@@ -3,56 +3,82 @@
 // One line under a finished task's outcome, for the person who started it: what went wrong, then one thing
 // to try next time. It is a bonus: on any failure it is not there.
 
-import { actOnTip, answerRoom, fetchRoomAdvice, type RoomAdvice, type Tip } from "./advice-api";
+import { actOnTip, answerRoom, failed, fetchRoomAdvice, keptLine, type RoomAdvice, type Tip, tipsChanged } from "./advice-api";
 import { button, el } from "./controls";
 import { icon } from "./icons";
+import { outLink } from "./links";
 
 const ANSWERS: [string, string][] = [
-  ["off_course", "Off course"], ["not_done", "Not really done"], ["hard_to_review", "Hard to review"], ["other", "Something else"],
+  ["off_course", "Off course"], ["not_done", "Not really done"], ["hard_to_review", "Hard to review"], ["other", "Something else"], ["fine", "Nothing"],
 ];
+const WHY: Record<string, string> = {
+  closed: "The pull request was closed without merging.",
+  reverted: "The change was reverted.",
+  handed_back: "Maku handed this back unfinished.",
+  changes_asked: "Someone asked for changes.",
+  human_commits: "Someone pushed commits to the pull request.",
+  steered: "People stepped in during a run.",
+};
 
 export function mountAdvice(roomID: string, get: typeof fetch = fetch): { el: HTMLElement; load(): void } {
-  const root = el("aside", { className: "advice", hidden: true });
-  root.setAttribute("aria-label", "A tip for next time");
+  const root = el("aside", { className: "advice", hidden: true, tabIndex: -1 });
+  root.setAttribute("aria-label", "After this task");
   root.setAttribute("aria-live", "polite");
   let loaded = false;
   let current: RoomAdvice | undefined;
 
   const canChange = (a?: RoomAdvice) => !!a?.answer && a.answer !== "closed" && a.answer !== "stopped";
-  const changeBtn = () => button("Change", "advice-change", () => question(true));
+  const words = (textContent: string) => el("span", { className: "advice-text", textContent });
+  const changeBtn = () => button("Change", "advice-change", () => { question(true); root.focus(); });
   const show = (...kids: Node[]) => { root.replaceChildren(...kids); root.hidden = kids.length === 0; };
+  // attempt runs one press. What it paints takes the focus the pressed button had; a failure leaves the
+  // line as it was, and says so.
   const attempt = async (work: () => Promise<void>) => {
-    root.querySelectorAll("button").forEach((b) => { b.disabled = true; });
-    try { await work(); } catch { show(); }
+    const buttons = [...root.querySelectorAll("button")];
+    root.querySelector(".advice-failed")?.remove();
+    buttons.forEach((b) => { b.disabled = true; });
+    try {
+      await work();
+      if (!root.hidden) root.focus();
+      document.dispatchEvent(new Event(tipsChanged));
+    } catch {
+      buttons.forEach((b) => { b.disabled = false; });
+      root.append(el("span", { className: "advice-failed", textContent: failed }));
+    }
   };
+  const answer = (id: string) => () => void attempt(async () => paint(await answerRoom(roomID, id, get), true));
   const question = (editing = false) => {
     const close = editing && current
-      ? button("", "advice-cancel", () => paint(current!))
-      : button("", "advice-close", () => void attempt(async () => paint(await answerRoom(roomID, "closed", get))));
+      ? button("", "advice-cancel", () => { paint(current!, true); root.focus(); })
+      : button("", "advice-close", answer("closed"));
     close.setAttribute("aria-label", editing ? "Cancel changing the answer" : "Close the question");
     close.append(icon("x"));
-    show(el("span", { className: "advice-text", textContent: "What went wrong?" }),
-      ...ANSWERS.map(([id, label]) => button(label, "advice-answer", () => void attempt(async () => paint(await answerRoom(roomID, id, get))))), close);
+    const why = editing ? "" : WHY[current?.why ?? ""] ?? "";
+    show(words(`${why} What went wrong?`.trim()), ...ANSWERS.map(([id, label]) => button(label, "advice-answer", answer(id))), close);
   };
   const offer = (t: Tip, changeable: boolean) => {
     if (t.state !== "open") return show();
     const extra = changeable ? [changeBtn()] : [];
-    if (t.kept) return show(el("span", { className: "advice-text", textContent: `It will be in your next request on ${t.repository}.` }), ...extra);
-    show(el("span", { className: "advice-text", textContent: t.line }),
+    if (t.kept) return show(words(keptLine(t)), ...extra);
+    const here = { ...t, room: t.room ?? roomID };
+    const line = words(`${t.line} `);
+    line.append(outLink("Source", t.source));
+    show(line,
       button("Add to my next task", "advice-keep", () => void attempt(async () => {
-        await actOnTip({ ...t, room: t.room ?? roomID }, "kept", get);
+        await actOnTip(here, "kept", get);
         const kept = { ...t, kept: true };
         if (current) current = { ...current, tip: kept };
         offer(kept, changeable);
       })),
-      button("Dismiss", "advice-dismiss", () => void attempt(async () => { await actOnTip({ ...t, room: t.room ?? roomID }, "dismissed", get); show(); })),
+      button("Dismiss", "advice-dismiss", () => void attempt(async () => { await actOnTip(here, "dismissed", get); show(); })),
       ...extra);
   };
-  const paint = (a: RoomAdvice) => {
+  // answered: the person has just said it, so an answer that brings no tip is acknowledged once.
+  const paint = (a: RoomAdvice, answered = false) => {
     current = a;
     if (a.ask) question(false);
     else if (a.tip) offer(a.tip, canChange(a));
-    else if (a.answer === "other") show(el("span", { className: "advice-text", textContent: "Noted." }), changeBtn());
+    else if (a.answer === "other" || answered && canChange(a)) show(words("Noted."), changeBtn());
     else show();
   };
 
@@ -61,7 +87,7 @@ export function mountAdvice(roomID: string, get: typeof fetch = fetch): { el: HT
     load() {
       if (loaded) return;
       loaded = true;
-      fetchRoomAdvice(roomID, get).then(paint, () => show());
+      fetchRoomAdvice(roomID, get).then((a) => paint(a), () => show());
     },
   };
 }
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/advice.ts web/test/advice.test.ts
git commit -m "fix(web): the question says why, and a failure says so"
```

## Task 7: The bell, touch sizes and the phone menu

**Files:**
- Modify: `web/src/app.css`
- Modify: `web/src/bell.ts`
- Test: `web/test/bell.test.ts`

**Interfaces:**
- Consumes: `tipsChanged`, `keptLine`, `failed` from task 5
- Produces: no new name

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/bell.test.ts
+++ b/web/test/bell.test.ts
@@ -35,7 +35,7 @@ test("opening the bell clears the unread dot via POST /api/advice/seen", async (
   const { btn, sent } = await bell([tip({ new: true }), tip({ entry: "split", new: true })]);
   expect(btn!.hasAttribute("data-new")).toBe(true);
   expect(btn!.getAttribute("aria-label")).toBe("Recommendations, something new");
-  expect(btn!.textContent).toBe("");
+  expect(btn!.textContent).toBe("Recommendations"); // no number; only the phone menu shows the name
   btn!.click();
   await settle();
   expect(sent[0].url).toBe("/api/advice/seen");
@@ -73,7 +73,7 @@ test("/system shows recommendation switches when enabled and omits them when dis
   const onApp = document.createElement("div");
   document.body.replaceChildren(onApp);
   await mountSettings(onApp, "/system", makeGet(true));
-  expect(onApp.querySelector(".settings-recommendations")?.textContent).toContain("Ask me what went wrong");
+  expect(onApp.querySelector(".settings-recommendations")?.textContent).toContain("After a task, ask what went wrong or suggest a tip");
   expect(onApp.querySelector<HTMLInputElement>("input[name=start]")?.checked).toBe(false);
 
   const offApp = document.createElement("div");
@@ -81,3 +81,28 @@ test("/system shows recommendation switches when enabled and omits them when dis
   await mountSettings(offApp, "/system", makeGet(false));
   expect(offApp.querySelector(".settings-recommendations")).toBeNull();
 });
+
+test("a failed act says so, and the tip stays", async () => {
+  const get = (async (url: string, init?: RequestInit) => {
+    if (init?.method === "POST") return new Response("no", { status: 503 });
+    return new Response(JSON.stringify(String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: true } } : { tips: [tip({})], ask: true, start: true }), { status: 200 });
+  }) as typeof fetch;
+  const host = document.createElement("div");
+  document.body.replaceChildren(host);
+  mountBell(host, get);
+  await settle(); await settle();
+  host.querySelector<HTMLButtonElement>("[data-act=bell-dismiss]")!.click();
+  await settle(); await settle();
+  expect(host.querySelector("[role=status]")!.textContent).toBe("That was not saved. Try again.");
+  expect(host.querySelector("[data-act=bell-dismiss]")).not.toBeNull();
+});
+
+test("the first tip of a page brings the bell without a reload", async () => {
+  const tips: object[] = [];
+  const { host } = await bell(tips);
+  expect(host.querySelector("[data-act=bell]")).toBeNull();
+  tips.push(tip({ new: true }));
+  document.dispatchEvent(new Event("maku:tips"));
+  await settle(); await settle();
+  expect(host.querySelector("[data-act=bell]")).not.toBeNull();
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/bell.test.ts
```

Expected: FAIL. Four tests.

- [ ] **Step 3: Make them pass**

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2824,3 +2824,15 @@ button.secondary:hover { color: var(--foreground); }
 .bell-panel li { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
 .bell-switches, .settings-switches { display: grid; gap: var(--space-2); padding-top: var(--space-2); border-top: 1px solid var(--border); }
 .bottom-more .bell-panel { position: static; width: auto; max-height: none; margin-top: var(--space-2); translate: none !important; }
+.advice:focus, .bell-panel [role="status"]:focus { outline: none; }
+:is(.advice, .bell-panel) button, .bell > button[data-act="bell"] { min-height: var(--hit); min-width: var(--hit); }
+.advice-text { flex-basis: 100%; }
+:is(.bell-switches, .settings-switches) label { display: flex; align-items: center; gap: var(--space-2); min-height: var(--hit); }
+.bell-panel p { margin: 0 0 var(--space-2); }
+/* The phone's More menu grows with the open panel: it scrolls, or its top would leave the screen. */
+.bottom-more { max-height: calc(100dvh - 88px); overflow-y: auto; }
+.bell-name { display: none; }
+.bottom-more .bell:not([hidden]) { display: grid; }
+.bottom-more .bell > button[data-act="bell"] { justify-content: flex-start; gap: 12px; padding: 0 12px; border: 0; background: transparent; font-size: var(--text-body); }
+.bottom-more .bell-name { display: inline; }
+.bottom-more .bell-panel { padding: var(--space-2) 0 0; border: 0; border-radius: 0; }
--- a/web/src/bell.ts
+++ b/web/src/bell.ts
@@ -4,11 +4,12 @@
 // a dot says an open tip has not been seen, and opening the panel clears it. Nothing in it is urgent, so
 // there is no number. It adds nothing when the install has recommendations off.
 
-import { actOnTip, type Advice, fetchAdvice, markTipsSeen, setSwitches, type Tip } from "./advice-api";
+import { actOnTip, type Advice, failed, fetchAdvice, keptLine, markTipsSeen, setSwitches, type Tip, tipsChanged } from "./advice-api";
 import { button, el } from "./controls";
 import { disclosure } from "./disclosure";
 import { icon } from "./icons";
 import { fetchInstall } from "./install-banner";
+import { outLink } from "./links";
 
 const DID = { open: "", used: "Used", dismissed: "Dismissed" } as const;
 
@@ -16,27 +17,37 @@ export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
   const slot = el("div", { className: "bell" });
   slot.hidden = true;
   host.append(slot);
-  void (async () => {
+  // With no tip yet it waits: a tip offered on this page brings the bell without a reload.
+  const start = async () => {
     const install = await fetchInstall(get);
     if (!install?.capabilities?.recommendations) { slot.remove(); return; }
     let advice = await fetchAdvice(get);
-    if (!advice.tips.length) { slot.remove(); return; }
+    if (!advice.tips.length) { document.addEventListener(tipsChanged, () => void start().catch(() => slot.remove()), { once: true }); return; }
     const btn = button("", "bell", () => {});
-    btn.append(icon("bell"));
+    btn.append(icon("bell"), el("span", { className: "bell-name", textContent: "Recommendations" }));
     const panel = el("div", { className: "bell-panel" });
     const mark = () => {
       const fresh = advice.tips.some((t) => t.new);
       btn.toggleAttribute("data-new", fresh);
       btn.setAttribute("aria-label", fresh ? "Recommendations, something new" : "Recommendations");
     };
-    const paint = () => { mark(); panel.replaceChildren(...contents(advice, act, flip)); };
+    const notice = el("p", { className: "hint", tabIndex: -1 });
+    notice.setAttribute("role", "status");
+    const paint = (said = "") => {
+      mark();
+      notice.textContent = said || "Only you see these.";
+      panel.replaceChildren(notice, ...contents(advice, act, flip));
+    };
     const act = (t: Tip, what: "kept" | "dismissed") => {
-      void actOnTip(t, what, get).then(async () => { advice = await fetchAdvice(get); paint(); }).catch(() => {});
+      void actOnTip(t, what, get).then(async () => {
+        advice = await fetchAdvice(get);
+        paint(what === "kept" ? keptLine(t) : "Dismissed.");
+      }).catch(() => paint(failed)).then(() => notice.focus());
     };
     const flip = (v: { ask: boolean; start: boolean }) => {
       const before = advice;
       advice = { ...advice, ...v };
-      void setSwitches(v, get).catch(() => { advice = before; paint(); });
+      void setSwitches(v, get).catch(() => { advice = before; paint(failed); });
     };
     paint();
     disclosure(btn, panel);
@@ -48,7 +59,9 @@ export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
     });
     slot.append(btn, panel);
     slot.hidden = false;
-  })().catch(() => slot.remove());
+    document.addEventListener(tipsChanged, () => { void fetchAdvice(get).then((a) => { advice = a; paint(); }).catch(() => {}); });
+  };
+  void start().catch(() => slot.remove());
 }
 
 function contents(a: Advice, act: (t: Tip, what: "kept" | "dismissed") => void, flip: (v: { ask: boolean; start: boolean }) => void): HTMLElement[] {
@@ -71,8 +84,8 @@ function contents(a: Advice, act: (t: Tip, what: "kept" | "dismissed") => void,
 // renderAdviceSwitches is shared by the bell panel and /system so users can turn recommendations off
 // before any tip exists.
 export function renderAdviceSwitches(a: Pick<Advice, "ask" | "start">, flip: (v: { ask: boolean; start: boolean }) => void, cls = "bell-switches"): HTMLElement {
-  const ask = check("ask", "Ask me what went wrong", a.ask);
-  const start = check("start", "Show a tip when I start a task", a.start);
+  const ask = check("ask", "After a task, ask what went wrong or suggest a tip", a.ask);
+  const start = check("start", "When I start a task, show a tip", a.start);
   const changed = () => flip({ ask: ask.input.checked, start: start.input.checked });
   ask.input.onchange = changed;
   start.input.onchange = changed;
@@ -85,6 +98,7 @@ function row(t: Tip, act: (t: Tip, what: "kept" | "dismissed") => void): HTMLEle
   const li = el("li");
   li.append(el("span", { textContent: t.line }));
   if (t.room) li.append(el("a", { href: `/r/${t.room}`, textContent: "Task" }));
+  li.append(outLink("Source", t.source));
   if (t.state !== "open") li.append(el("span", { className: "hint", textContent: DID[t.state] }));
   else {
     if (!t.kept) li.append(button("Add to my next task", "bell-keep", () => act(t, "kept")));
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/bell.ts web/test/bell.test.ts
git commit -m "fix(web): the bell fits a phone, says who sees it, and reports failures"
```

## Task 8: Documentation, bundle and a look at the pages

**Files:**
- Modify: `website/content/docs/use/recommendations.md`, `web/DESIGN.md`
- Regenerate: `internal/humanapi/ui/dist/`

- [ ] **Step 1: change the user page and the design notes**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -771,8 +771,13 @@ line, the live tail's age and a sandbox check's time (`evidence.ts`) say none.
 ## Recommendations & the bell
 
 Stage-1 recommendations stay quiet beside Maku's main workflow: one line under an ended task's
-outcome (`.advice`), one line on **New task** below the plan card (`.new-task-tip`), and a bell
+outcome (`.advice`), one line at the bottom of the **New task** form (`.new-task-tip`; with the
+plan when the repository is on **Auto**), and a bell
 icon (`.bell`) immediately before the theme toggle (and inside **More** on a phone). The bell is
 hidden until the person has at least one tip, carries no numeric badge (only a dot for unseen open
 tips, cleared on open), and keeps the two switches at the bottom of its panel as well as on
 `/system`.
+
+A press that fails leaves the line in place and says so; a press that works moves the focus to the
+line. The question starts with its reason. In **More** the bell shows its name, and the menu scrolls
+when it is taller than the screen.
--- a/website/content/docs/use/recommendations.md
+++ b/website/content/docs/use/recommendations.md
@@ -14,8 +14,13 @@ Once, when the person who started the task opens an ended room where someone had
 
 - the pull request was closed without merging,
 - a person asked for changes (a run started by a human review),
-- a person pushed their own commits before the merge (or updated the branch, which GitHub reports the same way), or
-- people stepped in at least twice during one run.
+- a person pushed their own commits before the merge (or updated the branch, which GitHub reports the same way),
+- people stepped in at least twice during one run, or
+- Maku handed the task back unfinished: a requirement was not met, its checks stayed red, or the
+  review rounds ran out.
+
+The line starts with the reason. Press **Nothing** when nothing was wrong: it brings no tip, and
+tells the install how often the question is misplaced.
 
 Tasks that stopped on a budget, stalled or got stuck skip the question and show the `smaller` tip
 directly (without writing a row until you keep or dismiss it). Routines, schedules, adopted
@@ -30,12 +35,13 @@ room see nothing, and sponsored callers get no tips.
 ## The built-in tips
 
 Each answer maps to the first entry in file order whose condition holds and that you have not
-dismissed for that repository. **Something else** stores **Noted.** and offers **Change**.
+dismissed for that repository. **Something else** and **Nothing** bring no
+tip, only **Noted.** and **Change**.
 
 | Entry | Answer | Condition | Tip |
 |---|---|---|---|
 | `scope` | Off course | No scope section | Next time, say what to leave alone: a path or a feature. |
-| `plan-first` | Off course | Over 10 changed files | Next time, ask for a plan first: add the `plan-first` label. |
+| `plan-first` | Off course | Over 10 changed files | Next time, ask for a plan first. |
 | `one-outcome` | Off course | Always | Next time, describe one result, and how you would see it. |
 | `acceptance-check` | Not really done | No acceptance check | Next time, add an acceptance check: a command that must pass. |
 | `edge-case` | Not really done | Always | Next time, name the case that was missed as a second check. |
@@ -47,16 +53,19 @@ dismissed for that repository. **Something else** stores **Noted.** and offers *
 
 - **Add to my next task** keeps a tip for your next start on that repository. On **New task**,
   a kept tip with starter text prefills only when its repository matches your selection and the
-  request is still empty; it is marked used when you submit **Plan** (or click **Add** on the plan
-  card). **Dismiss** hides that entry for that repository.
+  request is still empty; it is marked used when you submit **Plan**. **Dismiss** hides that entry
+  for that repository.
+- On **New task**, choosing a repository shows its tip once, before you press **Plan**. **Add** puts
+  its words in the request and marks it used; the cross only hides the line. With the repository on
+  **Auto** the tip comes with the plan: **Add** then changes your request, so press **Plan** again.
 - Tips also appear once in `maku start` and the MCP start form.
 - The **bell** icon sits beside the theme button (and in **More** on a phone) once you have at
   least one tip. A dot marks unseen open tips; opening the panel clears it.
 
 ## Controls and storage
 
-- Turn off **Ask me what went wrong** or **Show a tip when I start a task** at the bottom of the
-  bell panel or anytime on `/system`.
+- Turn off **After a task, ask what went wrong or suggest a tip** or **When I start a task, show a
+  tip** at the bottom of the bell panel or anytime on `/system`.
 - Turn the feature off for the whole install with `human.recommendations.enabled: false`, or omit
   individual entries with `human.recommendations.disabledEntries`.
 - Answers are deleted with their room, tips 90 days after their last change (dismissing clears the
````

- [ ] **Step 2: check the text**

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

Expected: exit 0.

- [ ] **Step 3: build and check**

```bash
(cd web && npm run build)
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0.

- [ ] **Step 4: look at it**, at 1280 and 390 px, light **and dark** (only the form and the bell were seen in dark while writing the plan):

| Do | Expect |
|---|---|
| Choose the repository, Add, Plan, Start | The tip shows before Plan. One plan, and Start works |
| Leave Auto: Plan, Add, then Start | The amber note; Start is grey. Plan again, and Start works |
| On Auto, tick Plan first with a tip on screen | The tip stays |
| Answer the question with the keyboard only | Tab continues from the line |
| 390 px: More, then the bell | "Projects" can still be reached by scrolling |

- [ ] **Step 5: commit**

```bash
git add website web/DESIGN.md internal/humanapi/ui/dist
git commit -m "docs: recommendations say why, and what each press does"
```

## Spec coverage

| Requirement | Task |
|---|---|
| FX1 | 4, 5 |
| FX2 | 3 |
| FX3 | 3, 5 |
| FX4 | 5 |
| FX5 | 1 |
| FX6 | 1, 7 |
| FX7 | 2 |
| FX8 | 2, 6, 7 |
| FX9 | 6, 7 |
| FX10 | 5, 6, 7 |
| FX11 | 2 (the counter), the first spec's R10, already amended |
