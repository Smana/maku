// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/lessons"
)

func TestTeachNumbersPerRepository(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	l1, err := s.TeachLesson(ctx, LessonInput{
		Repository: "Smana/Maku",
		Text:       "Run task chart:check before handoff.",
		Class:      "docs",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
		SourceURL:  "https://github.com/Smana/maku/pull/1#issuecomment-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if l1.Number != 1 || l1.Version != 1 || l1.State != lessons.Active || l1.Repository != "smana/maku" || l1.TaughtBy != "alice" {
		t.Fatalf("l1 = %+v", l1)
	}
	l2, err := s.TeachLesson(ctx, LessonInput{
		Repository: "smana/maku",
		Text:       "Keep migrations additive.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if l2.Number != 2 {
		t.Fatalf("l2.Number = %d, want 2", l2.Number)
	}

	other1, err := s.TeachLesson(ctx, LessonInput{
		Repository: "Smana/Cloud-Native-Ref",
		Text:       "Run task validate.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	if other1.Number != 1 {
		t.Fatalf("other1.Number = %d, want 1", other1.Number)
	}

	got, err := s.GetLesson(ctx, "SMANA/MAKU", 1)
	if err != nil || got.Text != l1.Text || got.SourceURL != l1.SourceURL {
		t.Fatalf("GetLesson = (%+v, %v)", got, err)
	}
	if _, err := s.GetLesson(ctx, "smana/maku", 999); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing GetLesson err = %v, want ErrNoLesson", err)
	}

	// Concurrent teaches on one repository yield 1..10 without gaps or duplicates.
	const workers = 10
	var wg sync.WaitGroup
	nums := make(chan int, workers)
	errs := make(chan error, workers)
	for i := range workers {
		wg.Go(func() {
			l, err := s.TeachLesson(ctx, LessonInput{
				Repository: "smana/concurrent",
				Text:       fmt.Sprintf("concurrent rule %d", i),
				DataClass:  "public",
				Origin:     "taught",
				Author:     "alice",
			})
			if err != nil {
				errs <- err
				return
			}
			nums <- l.Number
		})
	}
	wg.Wait()
	close(nums)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var gotNums []int
	for n := range nums {
		gotNums = append(gotNums, n)
	}
	slices.Sort(gotNums)
	wantNums := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if !slices.Equal(gotNums, wantNums) {
		t.Fatalf("concurrent numbers = %v, want %v", gotNums, wantNums)
	}
}

func TestTeachRefusesPastTheLimit(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/limit-test"

	for i := 1; i <= lessons.MaxOpenPerRepository; i++ {
		if _, err := s.TeachLesson(ctx, LessonInput{
			Repository: repo,
			Text:       fmt.Sprintf("rule %d", i),
			DataClass:  "public",
			Origin:     "taught",
			Author:     "alice",
		}); err != nil {
			t.Fatalf("teach %d: %v", i, err)
		}
	}

	_, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "rule 201",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	var ref *lessons.RefusedError
	if !errors.As(err, &ref) || ref.Code != lessons.LimitReached {
		t.Fatalf("201st teach err = %v, want *lessons.RefusedError{Code: limit_reached}", err)
	}

	// Codifying one open lesson frees a slot.
	if _, err := s.ActOnLesson(ctx, repo, 1, LessonActorAction{
		Action: lessons.Codify,
		Actor:  "alice",
	}); err != nil {
		t.Fatal(err)
	}
	next, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "rule 201 after codify",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatalf("teach after codify: %v", err)
	}
	if next.Number != 201 {
		t.Fatalf("next.Number = %d, want 201", next.Number)
	}
}

func TestActOnLessonFollowsTransition(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/act-test"

	created, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Check docs before merge.",
		Class:      "docs",
		Paths:      []string{"website/**"},
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Resuming an active lesson is refused as BadTransition.
	_, err = s.ActOnLesson(ctx, repo, created.Number, LessonActorAction{
		Action: lessons.Resume,
		Actor:  "alice",
	})
	var ref *lessons.RefusedError
	if !errors.As(err, &ref) || ref.Code != lessons.BadTransition {
		t.Fatalf("resume active err = %v, want BadTransition", err)
	}

	// Stop then resume succeeds and records two lesson_actions rows.
	stopped, err := s.ActOnLesson(ctx, repo, created.Number, LessonActorAction{
		Action: lessons.Stop,
		Actor:  "alice",
	})
	if err != nil || stopped.State != lessons.Stopped {
		t.Fatalf("stop = (%+v, %v)", stopped, err)
	}
	resumed, err := s.ActOnLesson(ctx, repo, created.Number, LessonActorAction{
		Action: lessons.Resume,
		Actor:  "bob",
	})
	if err != nil || resumed.State != lessons.Active {
		t.Fatalf("resume = (%+v, %v)", resumed, err)
	}

	// NotRelevant increments NotRelevantCount, keeps active, and records room and run.
	voted, err := s.ActOnLesson(ctx, repo, created.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "carol",
		RoomID: room,
		RunID:  "7f3cq2xz",
	})
	if err != nil || voted.State != lessons.Active || voted.NotRelevantCount != 1 {
		t.Fatalf("not_relevant = (%+v, %v)", voted, err)
	}

	var actions []string
	var gotRoom, gotRun string
	rows, err := s.pool.Query(ctx, `SELECT action, room_id, run_id FROM lesson_actions WHERE repository = $1 AND number = $2 ORDER BY action_id`, repo, created.Number)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a, rID, runID string
		if err := rows.Scan(&a, &rID, &runID); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
		if a == string(lessons.NotRelevant) {
			gotRoom, gotRun = rID, runID
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(actions, []string{"teach", "stop", "resume", "not_relevant"}) {
		t.Fatalf("actions = %v", actions)
	}
	if gotRoom != room || gotRun != "7f3cq2xz" {
		t.Fatalf("not_relevant stored room=%q run=%q, want %q and 7f3cq2xz", gotRoom, gotRun, room)
	}

	// Missing lesson returns ErrNoLesson.
	if _, err := s.ActOnLesson(ctx, repo, 999, LessonActorAction{Action: lessons.Stop, Actor: "alice"}); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing ActOnLesson err = %v, want ErrNoLesson", err)
	}

	// ListLessons filters by state and preserves attention ordering.
	all, err := s.ListLessons(ctx, repo, nil)
	if err != nil || len(all) != 1 || all[0].Number != created.Number {
		t.Fatalf("ListLessons(all) = (%+v, %v)", all, err)
	}
	noneStopped, err := s.ListLessons(ctx, repo, []lessons.State{lessons.Stopped})
	if err != nil || len(noneStopped) != 0 {
		t.Fatalf("ListLessons(stopped) = (%+v, %v), want empty", noneStopped, err)
	}
}

func TestRecallSelectsRecordsAndCounts(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/recall-test"

	for i := 1; i <= 10; i++ {
		if _, err := s.TeachLesson(ctx, LessonInput{
			Repository: repo,
			Text:       fmt.Sprintf("recall rule %d", i),
			DataClass:  "public",
			Origin:     "taught",
			Author:     "alice",
		}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "served" || len(res.Lessons) != 8 || res.Omitted != 2 {
		t.Fatalf("RecallLessons = outcome=%q len=%d omitted=%d, want served/8/2", res.Outcome, len(res.Lessons), res.Omitted)
	}

	// RecallCount and LastRecalledAt updated on the 8 served lessons, and 0 on the 2 omitted.
	all, err := s.ListLessons(ctx, repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	recalled := 0
	for _, l := range all {
		if l.RecallCount == 1 && l.LastRecalledAt != nil {
			recalled++
		} else if l.RecallCount != 0 || l.LastRecalledAt != nil {
			t.Fatalf("unexpected recall state on L-%d: count=%d last=%v", l.Number, l.RecallCount, l.LastRecalledAt)
		}
	}
	if recalled != 8 {
		t.Fatalf("recalled count = %d, want 8", recalled)
	}

	// Idempotent replay with the same RunID returns identical result without double counting.
	again, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Outcome != res.Outcome || len(again.Lessons) != len(res.Lessons) || again.Omitted != res.Omitted {
		t.Fatalf("idempotent RecallLessons mismatch: got %+v, want %+v", again, res)
	}
	recheck, err := s.GetLesson(ctx, repo, res.Lessons[0].Number)
	if err != nil || recheck.RecallCount != 1 {
		t.Fatalf("after replay RecallCount = %d (err %v), want 1", recheck.RecallCount, err)
	}

	// Skip: true records skipped run and zero lesson_recalls rows.
	skipped, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa3",
		Skip:       true,
	})
	if err != nil || skipped.Outcome != "skipped" || len(skipped.Lessons) != 0 || skipped.Omitted != 0 {
		t.Fatalf("skipped = (%+v, %v)", skipped, err)
	}

	// Empty repository -> outcome empty.
	empty, err := s.RecallLessons(ctx, LessonRecall{
		Repository: "smana/no-lessons",
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa4",
	})
	if err != nil || empty.Outcome != "empty" || len(empty.Lessons) != 0 {
		t.Fatalf("empty = (%+v, %v)", empty, err)
	}

	// RoomLessons lists all 3 runs for the room.
	runs, err := s.RoomLessons(ctx, room)
	if err != nil || len(runs) != 3 {
		t.Fatalf("RoomLessons = (%d runs, %v), want 3", len(runs), err)
	}
	if runs[0].RunID != "aaaaaaa2" || runs[0].Outcome != "served" || len(runs[0].Lessons) != 8 || runs[0].Omitted != 2 {
		t.Fatalf("runs[0] = %+v", runs[0])
	}
	if runs[1].RunID != "aaaaaaa3" || runs[1].Outcome != "skipped" || len(runs[1].Lessons) != 0 {
		t.Fatalf("runs[1] = %+v", runs[1])
	}
	if runs[2].RunID != "aaaaaaa4" || runs[2].Outcome != "empty" || len(runs[2].Lessons) != 0 {
		t.Fatalf("runs[2] = %+v", runs[2])
	}
}

func TestLessonsVocabularyMatchesSchema(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/vocab-test"

	for i, st := range lessons.States() {
		n := i + 1
		if _, err := s.pool.Exec(ctx, `INSERT INTO lessons (repository, number, state, data_class, origin)
			VALUES ($1, $2, $3, 'public', 'taught')`, repo, n, string(st)); err != nil {
			t.Fatalf("insert state %q: %v", st, err)
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO lesson_versions (repository, number, version, text, author)
			VALUES ($1, $2, 1, 'vocab check', 'alice')`, repo, n); err != nil {
			t.Fatalf("insert version for state %q: %v", st, err)
		}
	}
	for _, act := range lessons.Actions() {
		if _, err := s.pool.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
			VALUES ($1, 1, $2, 'alice')`, repo, string(act)); err != nil {
			t.Fatalf("insert action %q: %v", act, err)
		}
	}
}

func TestBrokerCannotRewriteLessonHistory(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/immutable-test"

	if _, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Never rewrite history.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, sql, code string
	}{
		{"update lesson_versions", `UPDATE lesson_versions SET text = 'forged'`, "42501"},
		{"delete lesson_versions", `DELETE FROM lesson_versions`, "42501"},
		{"truncate lesson_versions", `TRUNCATE lesson_versions`, "42501"},
		{"update lesson_actions", `UPDATE lesson_actions SET actor = 'mallory'`, "42501"},
		{"delete lesson_actions", `DELETE FROM lesson_actions`, "42501"},
		{"truncate lesson_actions", `TRUNCATE lesson_actions`, "42501"},
		{"delete lessons", `DELETE FROM lessons`, "42501"},
		{"change lesson repository", `UPDATE lessons SET repository = 'other/repo' WHERE repository = 'smana/immutable-test'`, "23514"},
		{"change lesson number", `UPDATE lessons SET number = 99 WHERE repository = 'smana/immutable-test'`, "23514"},
		{"change lesson origin", `UPDATE lessons SET origin = 'proposed' WHERE repository = 'smana/immutable-test'`, "23514"},
		{"change lesson data_class", `UPDATE lessons SET data_class = 'internal' WHERE repository = 'smana/immutable-test'`, "23514"},
		{"illegal state transition", `UPDATE lessons SET state = 'dismissed' WHERE repository = 'smana/immutable-test'`, "23514"},
		{"state transition without action row", `UPDATE lessons SET state = 'stopped' WHERE repository = 'smana/immutable-test'`, "23514"},
		{"update lesson_votes", `UPDATE lesson_votes SET actor = 'mallory'`, "42501"},
		{"delete lesson_votes", `DELETE FROM lesson_votes`, "42501"},
		{"truncate lesson_votes", `TRUNCATE lesson_votes`, "42501"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := inTx(ctx, s, tc.sql)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != tc.code {
				t.Fatalf("want SQLSTATE %s, got %v", tc.code, err)
			}
		})
	}

	// Same-state update succeeds.
	if err := inTx(ctx, s, `UPDATE lessons SET not_relevant_count = not_relevant_count + 1 WHERE repository = 'smana/immutable-test' AND number = 1`); err != nil {
		t.Fatalf("same-state update failed: %v", err)
	}
}

func TestRetentionPurgesOnlyOldStoppedAndDismissed(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	const repo = "smana/retention-test"

	// L-1: active, 91 days old -> kept
	l1, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "active old", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	// L-2: stopped 91 days ago -> purged (with cascades)
	l2, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "stopped old", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnLesson(ctx, repo, l2.Number, LessonActorAction{Action: lessons.Stop, Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	// L-3: stopped 89 days ago -> kept
	l3, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "stopped recent", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnLesson(ctx, repo, l3.Number, LessonActorAction{Action: lessons.Stop, Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	// L-4: dismissed 91 days ago -> purged (with cascades)
	l4, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "dismissed old", DataClass: "public", Origin: "proposed", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnLesson(ctx, repo, l4.Number, LessonActorAction{Action: lessons.Dismiss, Actor: "alice"}); err != nil {
		t.Fatal(err)
	}

	forge(t, super, `
		UPDATE lessons SET state_at = now() - interval '91 days' WHERE repository = 'smana/retention-test' AND number IN (1, 2, 4);
		UPDATE lessons SET state_at = now() - interval '89 days' WHERE repository = 'smana/retention-test' AND number = 3;
	`)

	// Retention cannot read lesson_versions.text or lesson_actions.actor.
	for _, sql := range []string{`SELECT text FROM lesson_versions`, `SELECT actor FROM lesson_actions`} {
		err := run(ctx, retention, sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Fatalf("%s: want SQLSTATE 42501, got %v", sql, err)
		}
	}

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	purged, err := r.PurgeLessons(ctx, time.Now())
	if err != nil || purged != 2 {
		t.Fatalf("PurgeLessons = (%d, %v), want (2, nil)", purged, err)
	}

	if _, err := s.GetLesson(ctx, repo, l1.Number); err != nil {
		t.Fatalf("active lesson L-1 should remain: %v", err)
	}
	if _, err := s.GetLesson(ctx, repo, l3.Number); err != nil {
		t.Fatalf("recent stopped lesson L-3 should remain: %v", err)
	}
	if _, err := s.GetLesson(ctx, repo, l2.Number); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("old stopped lesson L-2 should be purged, got %v", err)
	}
	if _, err := s.GetLesson(ctx, repo, l4.Number); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("old dismissed lesson L-4 should be purged, got %v", err)
	}

	// Verify cascade removed child rows for L-2 and L-4.
	var childCount int
	if err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM lesson_versions WHERE repository = $1 AND number IN (2, 4)) +
		(SELECT count(*) FROM lesson_actions WHERE repository = $1 AND number IN (2, 4))`, repo).Scan(&childCount); err != nil || childCount != 0 {
		t.Fatalf("cascaded child rows left = %d (err %v), want 0", childCount, err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestEditWritesANewVersion(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/edit-test"

	v1, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Run task docs before handoff.",
		Class:      "docs",
		Paths:      []string{"website/**"},
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
		SourceURL:  "https://github.com/Smana/maku/pull/1#issuecomment-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	v2, err := s.EditLesson(ctx, repo, v1.Number, 1, LessonEdit{
		Text:   ptr("Run task docs and site:check before handoff."),
		Class:  ptr("website"),
		Paths:  ptr([]string{"website/**", "docs/**"}),
		Author: "bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	if v2.Version != 2 || v2.Text != "Run task docs and site:check before handoff." ||
		v2.Class != "website" || !slices.Equal(v2.Paths, []string{"website/**", "docs/**"}) ||
		v2.TaughtBy != "bob" || v2.SourceURL != v1.SourceURL {
		t.Fatalf("v2 = %+v", v2)
	}

	// Partial edit preserves untouched fields and can clear class to general.
	v3, err := s.EditLesson(ctx, repo, v1.Number, 2, LessonEdit{
		Class:  ptr(""),
		Author: "carol",
	})
	if err != nil {
		t.Fatal(err)
	}
	if v3.Version != 3 || v3.Text != v2.Text || v3.Class != "" || !slices.Equal(v3.Paths, v2.Paths) || v3.TaughtBy != "carol" {
		t.Fatalf("v3 = %+v", v3)
	}

	var currentVer int
	if err := s.pool.QueryRow(ctx, `SELECT current_version FROM lessons WHERE repository = $1 AND number = $2`, repo, v1.Number).Scan(&currentVer); err != nil {
		t.Fatal(err)
	}
	if currentVer != 3 {
		t.Fatalf("lessons.current_version = %d, want 3", currentVer)
	}

	var versions []int
	var authors []string
	rows, err := s.pool.Query(ctx, `SELECT version, author FROM lesson_versions WHERE repository = $1 AND number = $2 ORDER BY version`, repo, v1.Number)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ver int
		var author string
		if err := rows.Scan(&ver, &author); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, ver)
		authors = append(authors, author)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(versions, []int{1, 2, 3}) || !slices.Equal(authors, []string{"alice", "bob", "carol"}) {
		t.Fatalf("versions=%v authors=%v", versions, authors)
	}

	var actions []string
	arows, err := s.pool.Query(ctx, `SELECT action FROM lesson_actions WHERE repository = $1 AND number = $2 ORDER BY action_id`, repo, v1.Number)
	if err != nil {
		t.Fatal(err)
	}
	defer arows.Close()
	for arows.Next() {
		var a string
		if err := arows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if err := arows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(actions, []string{"teach", "edit", "edit"}) {
		t.Fatalf("actions = %v, want [teach edit edit]", actions)
	}

	// Missing lesson returns ErrNoLesson; codified lesson refuses edit.
	if _, err := s.EditLesson(ctx, repo, 999, 1, LessonEdit{Text: ptr("x"), Author: "alice"}); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing edit err = %v, want ErrNoLesson", err)
	}
	if _, err := s.ActOnLesson(ctx, repo, v1.Number, LessonActorAction{Action: lessons.Codify, Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.EditLesson(ctx, repo, v1.Number, 3, LessonEdit{Text: ptr("after codify"), Author: "alice"})
	var ref *lessons.RefusedError
	if !errors.As(err, &ref) || ref.Code != lessons.BadTransition {
		t.Fatalf("codified edit err = %v, want BadTransition", err)
	}
}

func TestEditConflicts(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/edit-conflict"

	l, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Initial wording.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.EditLesson(ctx, repo, l.Number, 1, LessonEdit{
		Text:   ptr("First concurrent edit."),
		Author: "bob",
	}); err != nil {
		t.Fatal(err)
	}

	_, err = s.EditLesson(ctx, repo, l.Number, 1, LessonEdit{
		Text:   ptr("Stale concurrent edit."),
		Author: "carol",
	})
	if !errors.Is(err, ErrLessonVersionConflict) {
		t.Fatalf("stale edit err = %v, want ErrLessonVersionConflict", err)
	}

	got, err := s.GetLesson(ctx, repo, l.Number)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.Text != "First concurrent edit." || got.TaughtBy != "bob" {
		t.Fatalf("lesson after conflict = %+v", got)
	}
}

func TestRecallServesTheNewVersion(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/edit-recall"

	l, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Version one text.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	r1, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "eeeeeeee",
	})
	if err != nil || len(r1.Lessons) != 1 || r1.Lessons[0].Version != 1 || r1.Lessons[0].Text != "Version one text." {
		t.Fatalf("r1 = (%+v, %v)", r1, err)
	}

	if _, err := s.EditLesson(ctx, repo, l.Number, 1, LessonEdit{
		Text:   ptr("Version two text."),
		Author: "bob",
	}); err != nil {
		t.Fatal(err)
	}

	r2, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "fffffff2",
	})
	if err != nil || len(r2.Lessons) != 1 || r2.Lessons[0].Version != 2 || r2.Lessons[0].Text != "Version two text." {
		t.Fatalf("r2 = (%+v, %v)", r2, err)
	}

	var storedVer int
	if err := s.pool.QueryRow(ctx, `SELECT version FROM lesson_recalls WHERE run_id = 'fffffff2' AND repository = $1 AND number = $2`, repo, l.Number).Scan(&storedVer); err != nil {
		t.Fatal(err)
	}
	if storedVer != 2 {
		t.Fatalf("lesson_recalls.version = %d, want 2", storedVer)
	}

	runs, err := s.RoomLessons(ctx, room)
	if err != nil || len(runs) != 2 {
		t.Fatalf("RoomLessons = (%+v, %v)", runs, err)
	}
	if runs[0].Lessons[0].Version != 1 || runs[0].Lessons[0].Text != "Version one text." {
		t.Fatalf("historical run[0] changed: %+v", runs[0].Lessons[0])
	}
	if runs[1].Lessons[0].Version != 2 || runs[1].Lessons[0].Text != "Version two text." {
		t.Fatalf("run[1] = %+v", runs[1].Lessons[0])
	}
}

func TestThirdDistinctVoteSuspends(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/vote-suspend"

	l, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Always check chart render.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	v1, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "alice",
		RoomID: room,
		RunID:  "aaaaaaa2",
	})
	if err != nil || v1.State != lessons.Active || v1.NotRelevantCount != 1 || len(v1.Votes) != 1 {
		t.Fatalf("vote 1 = (%+v, %v)", v1, err)
	}
	v2, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "bob",
		RoomID: room,
		RunID:  "aaaaaaa2",
	})
	if err != nil || v2.State != lessons.Active || v2.NotRelevantCount != 2 || len(v2.Votes) != 2 {
		t.Fatalf("vote 2 = (%+v, %v)", v2, err)
	}
	v3, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "carol",
		RoomID: "bbbbbbb2",
		RunID:  "aaaaaaa3",
	})
	if err != nil || v3.State != lessons.Suspended || v3.NotRelevantCount != 3 || len(v3.Votes) != 3 {
		t.Fatalf("vote 3 = (%+v, %v)", v3, err)
	}
	if v3.Votes[0].Actor != "alice" || v3.Votes[1].Actor != "bob" || v3.Votes[2].Actor != "carol" || v3.Votes[2].RoomID != "bbbbbbb2" {
		t.Fatalf("votes = %+v", v3.Votes)
	}

	listed, err := s.ListLessons(ctx, repo, nil)
	if err != nil || len(listed) != 1 || len(listed[0].Votes) != 3 {
		t.Fatalf("ListLessons votes = (%+v, %v)", listed, err)
	}

	var actions []string
	rows, err := s.pool.Query(ctx, `SELECT action FROM lesson_actions WHERE repository = $1 AND number = $2 ORDER BY action_id`, repo, l.Number)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(actions, []string{"teach", "not_relevant", "not_relevant", "not_relevant", "suspend"}) {
		t.Fatalf("actions = %v", actions)
	}
}

func TestRepeatVoteCountsOnce(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/vote-repeat"

	l, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Avoid force pushes.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	for i := range 3 {
		got, recorded, err := s.ActOnLessonOnce(ctx, repo, l.Number, LessonActorAction{
			Action: lessons.NotRelevant,
			Actor:  "alice",
			RoomID: room,
			RunID:  "aaaaaaa2",
		})
		wantRecorded := i == 0
		if err != nil || recorded != wantRecorded || got.State != lessons.Active || got.NotRelevantCount != 1 || len(got.Votes) != 1 {
			t.Fatalf("repeat vote %d by alice = (%+v, recorded=%v, %v), want recorded=%v", i, got, recorded, err, wantRecorded)
		}
	}

	got, recorded, err := s.ActOnLessonOnce(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "bob",
		RoomID: room,
		RunID:  "aaaaaaa3",
	})
	if err != nil || !recorded || got.State != lessons.Active || got.NotRelevantCount != 2 || len(got.Votes) != 2 {
		t.Fatalf("second distinct voter = (%+v, recorded=%v, %v)", got, recorded, err)
	}
	var actionCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM lesson_actions WHERE repository = $1 AND number = $2 AND action = 'not_relevant'`,
		repo, l.Number).Scan(&actionCount); err != nil {
		t.Fatal(err)
	}
	if actionCount != 2 {
		t.Fatalf("not_relevant action rows = %d, want 2", actionCount)
	}
}

func TestSuspendedIsNotRecalled(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/vote-recall"

	l1, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Lesson to be suspended.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Active lesson remains.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, actor := range []string{"alice", "bob", "carol"} {
		if _, err := s.ActOnLesson(ctx, repo, l1.Number, LessonActorAction{
			Action: lessons.NotRelevant,
			Actor:  actor,
			RoomID: room,
			RunID:  "aaaaaaa2",
		}); err != nil {
			t.Fatal(err)
		}
	}

	if omitted, err := s.LatestOmittedRecallRun(ctx, repo); err != nil || omitted != 0 {
		t.Fatalf("LatestOmittedRecallRun before recall = (%d, %v), want (0, nil)", omitted, err)
	}

	res, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa3",
	})
	if err != nil || len(res.Lessons) != 1 || res.Lessons[0].Number != l2.Number {
		t.Fatalf("RecallLessons = (%+v, %v), want only L-%d", res, err, l2.Number)
	}
	if res.Lessons[0].FirstRecalledAt == nil {
		t.Fatal("FirstRecalledAt should be populated after first recall")
	}

	// Verify LatestOmittedRecallRun reports omitted count from latest run.
	for i := range 9 {
		if _, err := s.TeachLesson(ctx, LessonInput{
			Repository: repo,
			Text:       fmt.Sprintf("Extra active lesson %d.", i),
			DataClass:  "public",
			Origin:     "taught",
			Author:     "alice",
		}); err != nil {
			t.Fatal(err)
		}
	}
	capped, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "aaaaaaa4",
	})
	if err != nil || capped.Omitted != 2 {
		t.Fatalf("capped recall = (%+v, %v), want omitted=2", capped, err)
	}
	if omitted, err := s.LatestOmittedRecallRun(ctx, repo); err != nil || omitted != 2 {
		t.Fatalf("LatestOmittedRecallRun = (%d, %v), want (2, nil)", omitted, err)
	}
}

func TestResumeClearsVotes(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/vote-resume"

	l, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Keep PRs small.",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"alice", "bob", "carol"} {
		if _, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
			Action: lessons.NotRelevant,
			Actor:  actor,
			RoomID: room,
			RunID:  "aaaaaaa2",
		}); err != nil {
			t.Fatal(err)
		}
	}

	resumed, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.Resume,
		Actor:  "alice",
	})
	if err != nil || resumed.State != lessons.Active || resumed.NotRelevantCount != 0 || len(resumed.Votes) != 0 {
		t.Fatalf("resumed = (%+v, %v)", resumed, err)
	}

	// Historical epoch 0 votes remain in lesson_votes (append-only, never deleted).
	var totalVotes int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM lesson_votes WHERE repository = $1 AND number = $2`, repo, l.Number).Scan(&totalVotes); err != nil {
		t.Fatal(err)
	}
	if totalVotes != 3 {
		t.Fatalf("historical lesson_votes rows = %d, want 3", totalVotes)
	}

	// Previous voter alice starts from zero again in the new vote epoch.
	v1, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.NotRelevant,
		Actor:  "alice",
		RoomID: room,
		RunID:  "aaaaaaa3",
	})
	if err != nil || v1.State != lessons.Active || v1.NotRelevantCount != 1 || len(v1.Votes) != 1 {
		t.Fatalf("post-resume vote 1 = (%+v, %v)", v1, err)
	}
}

func TestDormantAfter90DaysUnused(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	const repo = "smana/dormant-test"

	l1, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "recalled 91d ago", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "recalled 89d ago", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	l3, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "never recalled 91d old", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	l4, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "never recalled 89d old", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	forge(t, super, `
		UPDATE lessons SET created_at = now() - interval '100 days', state_at = now() - interval '100 days', last_recalled_at = now() - interval '91 days' WHERE repository = 'smana/dormant-test' AND number = 1;
		UPDATE lessons SET created_at = now() - interval '100 days', state_at = now() - interval '100 days', last_recalled_at = now() - interval '89 days' WHERE repository = 'smana/dormant-test' AND number = 2;
		UPDATE lessons SET created_at = now() - interval '91 days', state_at = now() - interval '91 days' WHERE repository = 'smana/dormant-test' AND number = 3;
		UPDATE lessons SET created_at = now() - interval '89 days', state_at = now() - interval '89 days' WHERE repository = 'smana/dormant-test' AND number = 4;
	`)

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	moved, err := r.MarkDormantLessons(ctx, time.Now())
	if err != nil || moved != 2 {
		t.Fatalf("MarkDormantLessons = (%d, %v), want (2, nil)", moved, err)
	}

	for _, tc := range []struct {
		num  int
		want lessons.State
	}{
		{l1.Number, lessons.Dormant},
		{l2.Number, lessons.Active},
		{l3.Number, lessons.Dormant},
		{l4.Number, lessons.Active},
	} {
		got, err := s.GetLesson(ctx, repo, tc.num)
		if err != nil || got.State != tc.want {
			t.Fatalf("L-%d = (%+v, %v), want state %s", tc.num, got, err, tc.want)
		}
	}

	// Each dormant lesson has a dormant action recorded by system:retention.
	for _, num := range []int{l1.Number, l3.Number} {
		var actor string
		if err := s.pool.QueryRow(ctx, `SELECT actor FROM lesson_actions WHERE repository = $1 AND number = $2 AND action = 'dormant'`, repo, num).Scan(&actor); err != nil {
			t.Fatalf("L-%d dormant action query: %v", num, err)
		}
		if actor != "system:retention" {
			t.Fatalf("L-%d dormant actor = %q, want system:retention", num, actor)
		}
	}

	// Dormant lessons are not recalled.
	res, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		RoomID:     room,
		RunID:      "ddddddd2",
	})
	if err != nil || len(res.Lessons) != 2 {
		t.Fatalf("RecallLessons after dormancy = (%+v, %v), want 2 active lessons", res, err)
	}

	// Second run marks nothing more.
	again, err := r.MarkDormantLessons(ctx, time.Now())
	if err != nil || again != 0 {
		t.Fatalf("second MarkDormantLessons = (%d, %v), want (0, nil)", again, err)
	}
}

func TestRetentionCannotStopOrActivate(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	const repo = "smana/retention-auth"

	l1, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "active lesson", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "old lesson", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	forge(t, super, `UPDATE lessons SET created_at = now() - interval '91 days', state_at = now() - interval '91 days' WHERE repository = 'smana/retention-auth' AND number = 2`)

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	if moved, err := r.MarkDormantLessons(ctx, time.Now()); err != nil || moved != 1 {
		t.Fatalf("MarkDormantLessons = (%d, %v), want (1, nil)", moved, err)
	}

	for _, tc := range []struct {
		name, sql string
	}{
		{"stop active lesson", `UPDATE lessons SET state = 'stopped', state_at = now() WHERE repository = 'smana/retention-auth' AND number = 1`},
		{"self-update active lesson to active", `UPDATE lessons SET state = 'active', state_at = now() WHERE repository = 'smana/retention-auth' AND number = 1`},
		{"backdate state_at on dormant", `UPDATE lessons SET state = 'dormant', state_at = now() - interval '1 day' WHERE repository = 'smana/retention-auth' AND number = 1`},
		{"mutate class column", `UPDATE lessons SET class = 'forged' WHERE repository = 'smana/retention-auth' AND number = 1`},
		{"insert non-dormant action", `INSERT INTO lesson_actions (repository, number, action, actor) VALUES ('smana/retention-auth', 1, 'stop', 'system:retention')`},
		{"read lessons.class", `SELECT class FROM lessons`},
		{"read lesson_actions.actor", `SELECT actor FROM lesson_actions`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(ctx, retention, tc.sql)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "42501" {
				t.Fatalf("%s: want SQLSTATE 42501, got %v", tc.name, err)
			}
		})
	}

	// Updating a dormant lesson back to active or deleting it is blocked by RLS (0 rows affected).
	tag, err := r.pool.Exec(ctx, `UPDATE lessons SET state = 'active', state_at = now() WHERE repository = $1 AND number = $2`, repo, l2.Number)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("reactivate dormant as retention: rows=%d err=%v, want 0 rows", tag.RowsAffected(), err)
	}
	tag, err = r.pool.Exec(ctx, `DELETE FROM lessons WHERE repository = $1 AND number = $2`, repo, l2.Number)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("delete dormant as retention: rows=%d err=%v, want 0 rows", tag.RowsAffected(), err)
	}
	if got1, err := s.GetLesson(ctx, repo, l1.Number); err != nil || got1.State != lessons.Active {
		t.Fatalf("L-1 = (%+v, %v), want active", got1, err)
	}
	if got2, err := s.GetLesson(ctx, repo, l2.Number); err != nil || got2.State != lessons.Dormant {
		t.Fatalf("L-2 = (%+v, %v), want dormant", got2, err)
	}
}

func TestResumeRestartsTheClock(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	const repo = "smana/resume-clock"

	l, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "Old recalled lesson.", DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	forge(t, super, `UPDATE lessons SET created_at = now() - interval '100 days', state_at = now() - interval '100 days', last_recalled_at = now() - interval '95 days' WHERE repository = 'smana/resume-clock' AND number = 1`)

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	if moved, err := r.MarkDormantLessons(ctx, time.Now()); err != nil || moved != 1 {
		t.Fatalf("initial MarkDormantLessons = (%d, %v), want (1, nil)", moved, err)
	}

	resumed, err := s.ActOnLesson(ctx, repo, l.Number, LessonActorAction{
		Action: lessons.Resume,
		Actor:  "alice",
	})
	if err != nil || resumed.State != lessons.Active {
		t.Fatalf("resume = (%+v, %v)", resumed, err)
	}

	// Same night: stays active even though last_recalled_at is still 95 days ago.
	if moved, err := r.MarkDormantLessons(ctx, time.Now()); err != nil || moved != 0 {
		t.Fatalf("same-night MarkDormantLessons = (%d, %v), want (0, nil)", moved, err)
	}
	// 89 days after resume: still active.
	if moved, err := r.MarkDormantLessons(ctx, time.Now().Add(89*24*time.Hour)); err != nil || moved != 0 {
		t.Fatalf("89d MarkDormantLessons = (%d, %v), want (0, nil)", moved, err)
	}
	// 91 days after resume: becomes dormant again.
	if moved, err := r.MarkDormantLessons(ctx, time.Now().Add(91*24*time.Hour)); err != nil || moved != 1 {
		t.Fatalf("91d MarkDormantLessons = (%d, %v), want (1, nil)", moved, err)
	}
}

func TestCodifyStoreLifecycle(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/codify-test"

	l1, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Run task chart:check before handoff.",
		Class:      "docs",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := s.TeachLesson(ctx, LessonInput{
		Repository: repo,
		Text:       "Run go test -race.",
		Class:      "",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetCodifyPR(ctx, repo, l1.Number, 42); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetLesson(ctx, repo, l1.Number)
	if err != nil || got.CodifyPR == nil || *got.CodifyPR != 42 {
		t.Fatalf("after SetCodifyPR: got = (%+v, %v)", got, err)
	}

	codifying, err := s.CodifyingLessons(ctx)
	if err != nil || len(codifying) != 1 || codifying[0].Number != l1.Number || codifying[0].CodifyPR == nil || *codifying[0].CodifyPR != 42 {
		t.Fatalf("CodifyingLessons = (%+v, %v), want [L-%d PR 42]", codifying, err, l1.Number)
	}

	// Closed unmerged: clears codify_pr, keeps lesson active and recallable.
	unmerged, err := s.FinishCodify(ctx, repo, l1.Number, false)
	if err != nil || unmerged.State != lessons.Active || unmerged.CodifyPR != nil {
		t.Fatalf("FinishCodify(false) = (%+v, %v)", unmerged, err)
	}
	if list, err := s.CodifyingLessons(ctx); err != nil || len(list) != 0 {
		t.Fatalf("CodifyingLessons after unmerged = (%+v, %v), want empty", list, err)
	}
	rec1, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		Class:      "docs",
		RoomID:     room,
		RunID:      "ccccccc2",
	})
	if err != nil || len(rec1.Lessons) != 2 {
		t.Fatalf("recall after unmerged = (%+v, %v), want 2 lessons", rec1, err)
	}

	// Re-open codify PR and merge: active -> codified, keeps codify_pr, records codify action, not recalled.
	if err := s.SetCodifyPR(ctx, repo, l1.Number, 43); err != nil {
		t.Fatal(err)
	}
	merged, err := s.FinishCodify(ctx, repo, l1.Number, true)
	if err != nil || merged.State != lessons.Codified || merged.CodifyPR == nil || *merged.CodifyPR != 43 {
		t.Fatalf("FinishCodify(true) = (%+v, %v)", merged, err)
	}
	if list, err := s.CodifyingLessons(ctx); err != nil || len(list) != 0 {
		t.Fatalf("CodifyingLessons after merge = (%+v, %v), want empty", list, err)
	}
	var codifyActor string
	if err := s.pool.QueryRow(ctx, `SELECT actor FROM lesson_actions WHERE repository = $1 AND number = $2 AND action = 'codify'`, repo, l1.Number).Scan(&codifyActor); err != nil {
		t.Fatalf("codify action query: %v", err)
	}
	if codifyActor != "system:factory" {
		t.Fatalf("codify actor = %q, want system:factory", codifyActor)
	}

	rec2, err := s.RecallLessons(ctx, LessonRecall{
		Repository: repo,
		DataClass:  "public",
		Class:      "docs",
		RoomID:     room,
		RunID:      "ccccccc3",
	})
	if err != nil || len(rec2.Lessons) != 1 || rec2.Lessons[0].Number != l2.Number {
		t.Fatalf("recall after codify = (%+v, %v), want only L-%d", rec2, err, l2.Number)
	}

	// Error paths.
	if err := s.SetCodifyPR(ctx, repo, 999, 10); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing SetCodifyPR err = %v, want ErrNoLesson", err)
	}
	if _, err := s.FinishCodify(ctx, repo, 999, true); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing FinishCodify err = %v, want ErrNoLesson", err)
	}
	err = s.SetCodifyPR(ctx, repo, l1.Number, 44)
	var ref *lessons.RefusedError
	if !errors.As(err, &ref) || ref.Code != lessons.BadTransition {
		t.Fatalf("SetCodifyPR on codified err = %v, want BadTransition", err)
	}
	_, err = s.FinishCodify(ctx, repo, l1.Number, true)
	if !errors.As(err, &ref) || ref.Code != lessons.BadTransition {
		t.Fatalf("FinishCodify(true) on codified err = %v, want BadTransition", err)
	}
}

// Ruling R9, atomically: SetCodifyPROnce never takes a lesson over from another codify pull
// request (a steering one, say); the same pull request again is a no-op, and an unset one is set.
func TestSetCodifyPROnceNeverTakesOverAnotherPullRequest(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/codify-once"
	l, err := s.TeachLesson(ctx, LessonInput{Repository: repo, Text: "Run task chart:check.", Class: "docs",
		DataClass: "public", Origin: "taught", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCodifyPROnce(ctx, repo, l.Number, 7); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if err := s.SetCodifyPROnce(ctx, repo, l.Number, 7); err != nil {
		t.Fatalf("the same pull request: %v", err)
	}
	var ref *lessons.RefusedError
	if err := s.SetCodifyPROnce(ctx, repo, l.Number, 42); !errors.As(err, &ref) || ref.Code != lessons.BadTransition ||
		!strings.Contains(ref.Detail, "#7") {
		t.Fatalf("another pull request: %v, want BadTransition naming #7", err)
	}
	if got, err := s.GetLesson(ctx, repo, l.Number); err != nil || got.CodifyPR == nil || *got.CodifyPR != 7 {
		t.Fatalf("after the refusal: %+v %v, want codify PR 7", got, err)
	}
	if err := s.SetCodifyPROnce(ctx, repo, 999, 1); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("missing: %v, want ErrNoLesson", err)
	}
	if err := s.SetCodifyPR(ctx, repo, l.Number, 42); err != nil { // a maintainer's codify still supersedes
		t.Fatalf("SetCodifyPR: %v", err)
	}
}

func TestTeachLessonIsIdempotentBySourceURL(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const repo = "smana/idempotent-teach"
	const src = "https://github.com/Smana/idempotent-teach/pull/7#issuecomment-501"

	l1, created1, err := s.TeachLessonOnce(ctx, LessonInput{
		Repository: "Smana/Idempotent-Teach",
		Text:       "Run task check before handoff.",
		Class:      "docs",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
		SourceURL:  src,
	})
	if err != nil || !created1 || l1.Number != 1 {
		t.Fatalf("first TeachLessonOnce = (%+v, %v, %v), want created=true number=1", l1, created1, err)
	}

	// Replaying the same source_url (even with different repo case) returns the existing lesson with created=false.
	l2, created2, err := s.TeachLessonOnce(ctx, LessonInput{
		Repository: repo,
		Text:       "Run task check before handoff.",
		Class:      "docs",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
		SourceURL:  src,
	})
	if err != nil || created2 || l2.Number != l1.Number || l2.Text != l1.Text {
		t.Fatalf("replay TeachLessonOnce = (%+v, %v, %v), want created=false number=%d", l2, created2, err, l1.Number)
	}

	var lessonCount, actionCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM lessons WHERE repository = $1`, repo).Scan(&lessonCount); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM lesson_actions WHERE repository = $1 AND action = 'teach'`, repo).Scan(&actionCount); err != nil {
		t.Fatal(err)
	}
	if lessonCount != 1 || actionCount != 1 {
		t.Fatalf("counts = (lessons=%d, actions=%d), want (1, 1)", lessonCount, actionCount)
	}

	// Fill up to MaxOpenPerRepository with empty source_url (must not deduplicate on "").
	for i := 2; i <= lessons.MaxOpenPerRepository; i++ {
		ln, cr, err := s.TeachLessonOnce(ctx, LessonInput{
			Repository: repo,
			Text:       fmt.Sprintf("rule %d", i),
			DataClass:  "public",
			Origin:     "taught",
			Author:     "alice",
		})
		if err != nil || !cr || ln.Number != i {
			t.Fatalf("fill %d: (%+v, %v, %v)", i, ln, cr, err)
		}
	}

	// At the repository limit, replaying an existing source_url still succeeds idempotently.
	l3, created3, err := s.TeachLessonOnce(ctx, LessonInput{
		Repository: repo,
		Text:       "Run task check before handoff.",
		Class:      "docs",
		DataClass:  "public",
		Origin:     "taught",
		Author:     "alice",
		SourceURL:  src,
	})
	if err != nil || created3 || l3.Number != 1 {
		t.Fatalf("replay at limit = (%+v, %v, %v), want created=false number=1", l3, created3, err)
	}
}
