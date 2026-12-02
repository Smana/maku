// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"slices"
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
