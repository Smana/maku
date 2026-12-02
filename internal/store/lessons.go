// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/lessons"
)

// ErrNoLesson reports a repository lesson that does not exist.
var ErrNoLesson = errors.New("no such lesson")

// LessonInput holds the fields required to teach or propose a new repository lesson.
type LessonInput struct {
	Repository string
	Text       string
	Class      string
	DataClass  string
	Origin     string
	Author     string
	SourceURL  string
	Paths      []string
}

// Lesson is one repository lesson together with its active or recalled version metadata.
type Lesson struct {
	Repository       string
	Number           int
	Version          int
	State            lessons.State
	Text             string
	Class            string
	DataClass        string
	Origin           string
	TaughtBy         string
	SourceURL        string
	Paths            []string
	RecallCount      int
	LastRecalledAt   *time.Time
	NotRelevantCount int
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// LessonActorAction is an actor's typed gesture on an existing lesson.
type LessonActorAction struct {
	Action lessons.Action
	Actor  string
	RoomID string
	RunID  string
}

// LessonRecall requests lesson selection and recording for a single run.
type LessonRecall struct {
	Repository string
	DataClass  string
	Class      string
	RoomID     string
	RunID      string
	Skip       bool
}

// LessonRecallResult is the outcome and selected lessons of one recall call.
type LessonRecallResult struct {
	Outcome string
	Lessons []Lesson
	Omitted int
}

// LessonRecallRun summarizes one recorded recall event in a room.
type LessonRecallRun struct {
	RunID   string
	Outcome string
	Omitted int
	At      time.Time
	Lessons []Lesson
}

type lessonQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

const lessonSelectCols = `l.repository, l.number, v.version, l.state, v.text, v.class, l.data_class,
	l.origin, v.author, v.source_url, v.paths, l.recall_count, l.last_recalled_at,
	l.not_relevant_count, l.created_at, l.updated_at`

func scanLesson(row pgx.Row) (Lesson, error) {
	var l Lesson
	var state string
	err := row.Scan(
		&l.Repository, &l.Number, &l.Version, &state, &l.Text, &l.Class, &l.DataClass,
		&l.Origin, &l.TaughtBy, &l.SourceURL, &l.Paths, &l.RecallCount, &l.LastRecalledAt,
		&l.NotRelevantCount, &l.CreatedAt, &l.UpdatedAt,
	)
	if err != nil {
		return Lesson{}, err
	}
	l.State = lessons.State(state)
	if l.Paths == nil {
		l.Paths = []string{}
	}
	l.CreatedAt = l.CreatedAt.UTC()
	l.UpdatedAt = l.UpdatedAt.UTC()
	if l.LastRecalledAt != nil {
		t := l.LastRecalledAt.UTC()
		l.LastRecalledAt = &t
	}
	return l, nil
}

// TeachLesson inserts a new lesson at version 1 with its teach action under a per-repository
// advisory lock, assigning the next per-repository number and enforcing MaxOpenPerRepository.
func (s *Store) TeachLesson(ctx context.Context, in LessonInput) (Lesson, error) {
	repo := strings.ToLower(in.Repository)
	origin := in.Origin
	if origin == "" {
		origin = "taught"
	}
	state := lessons.Active
	if origin == "proposed" {
		state = lessons.Proposed
	}
	dataClass := in.DataClass
	if dataClass == "" {
		dataClass = "public"
	}
	paths := in.Paths
	if paths == nil {
		paths = []string{}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lesson{}, fmt.Errorf("store: teach lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('lessons:' || $1))`, repo); err != nil {
		return Lesson{}, fmt.Errorf("store: teach lesson lock: %w", err)
	}

	var openCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM lessons WHERE repository = $1 AND state NOT IN ('codified', 'dismissed')`,
		repo).Scan(&openCount); err != nil {
		return Lesson{}, fmt.Errorf("store: count open lessons: %w", err)
	}
	if openCount >= lessons.MaxOpenPerRepository {
		return Lesson{}, &lessons.RefusedError{
			Code:   lessons.LimitReached,
			Detail: fmt.Sprintf("%d open lessons (limit %d)", openCount, lessons.MaxOpenPerRepository),
		}
	}

	var number int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(number), 0) + 1 FROM lessons WHERE repository = $1`, repo).Scan(&number); err != nil {
		return Lesson{}, fmt.Errorf("store: next lesson number: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO lessons (repository, number, state, state_at, data_class, origin, current_version, class, paths)
		VALUES ($1, $2, $3, now(), $4, $5, 1, $6, $7)`,
		repo, number, string(state), dataClass, origin, in.Class, paths); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_versions (repository, number, version, text, author, source_url, class, paths)
		VALUES ($1, $2, 1, $3, $4, $5, $6, $7)`,
		repo, number, in.Text, in.Author, in.SourceURL, in.Class, paths); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson version: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
		VALUES ($1, $2, $3, $4)`,
		repo, number, string(lessons.Teach), in.Author); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson action: %w", err)
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, fmt.Errorf("store: teach lesson commit: %w", err)
	}
	return out, nil
}

// GetLesson returns the current version of repository lesson number, or ErrNoLesson.
func (s *Store) GetLesson(ctx context.Context, repository string, number int) (Lesson, error) {
	return getLessonQ(ctx, s.pool, strings.ToLower(repository), number)
}

func getLessonQ(ctx context.Context, q lessonQuerier, repo string, number int) (Lesson, error) {
	l, err := scanLesson(q.QueryRow(ctx, `SELECT `+lessonSelectCols+`
		FROM lessons l
		JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
		WHERE l.repository = $1 AND l.number = $2`, repo, number))
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, fmt.Errorf("store: get lesson %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("store: get lesson %s#%d: %w", repo, number, err)
	}
	return l, nil
}

// ListLessons lists repository lessons, optionally filtered to states, with attention-needing
// states (suspended, proposed) ordered first and newest updates first.
func (s *Store) ListLessons(ctx context.Context, repository string, states []lessons.State) ([]Lesson, error) {
	repo := strings.ToLower(repository)
	var rows pgx.Rows
	var err error
	if len(states) == 0 {
		rows, err = s.pool.Query(ctx, `SELECT `+lessonSelectCols+`
			FROM lessons l
			JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
			WHERE l.repository = $1
			ORDER BY CASE l.state WHEN 'suspended' THEN 0 WHEN 'proposed' THEN 1 ELSE 2 END, l.updated_at DESC, l.number DESC`,
			repo)
	} else {
		stateStrs := make([]string, len(states))
		for i, st := range states {
			stateStrs[i] = string(st)
		}
		rows, err = s.pool.Query(ctx, `SELECT `+lessonSelectCols+`
			FROM lessons l
			JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
			WHERE l.repository = $1 AND l.state = ANY($2::text[])
			ORDER BY CASE l.state WHEN 'suspended' THEN 0 WHEN 'proposed' THEN 1 ELSE 2 END, l.updated_at DESC, l.number DESC`,
			repo, stateStrs)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list lessons: %w", err)
	}
	defer rows.Close()

	var out []Lesson
	for rows.Next() {
		l, err := scanLesson(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan lesson: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list lessons: %w", err)
	}
	return out, nil
}

// ActOnLesson applies a typed action to repository lesson number, recording an audit row in
// lesson_actions in the same transaction.
func (s *Store) ActOnLesson(ctx context.Context, repository string, number int, a LessonActorAction) (Lesson, error) {
	repo := strings.ToLower(repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lesson{}, fmt.Errorf("store: act on lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentStr string
	err = tx.QueryRow(ctx, `SELECT state FROM lessons WHERE repository = $1 AND number = $2 FOR UPDATE`, repo, number).Scan(&currentStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, fmt.Errorf("store: act on lesson %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("store: lock lesson %s#%d: %w", repo, number, err)
	}
	current := lessons.State(currentStr)

	if a.Action == lessons.NotRelevant {
		if _, err := tx.Exec(ctx, `UPDATE lessons SET not_relevant_count = not_relevant_count + 1
			WHERE repository = $1 AND number = $2`, repo, number); err != nil {
			return Lesson{}, fmt.Errorf("store: increment not_relevant_count: %w", err)
		}
	} else {
		next, err := lessons.Transition(current, a.Action)
		if err != nil {
			return Lesson{}, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: fmt.Sprintf("cannot %s a %s lesson", a.Action, current),
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE lessons SET state = $3, state_at = now()
			WHERE repository = $1 AND number = $2`, repo, number, string(next)); err != nil {
			return Lesson{}, fmt.Errorf("store: update lesson state: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor, room_id, run_id)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		repo, number, string(a.Action), a.Actor, a.RoomID, a.RunID); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson action: %w", err)
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, fmt.Errorf("store: act on lesson commit: %w", err)
	}
	return out, nil
}

// RecallLessons selects active repository lessons for req, records the recall run and per-lesson
// recalls, and updates recall counters in one idempotent transaction keyed by req.RunID.
func (s *Store) RecallLessons(ctx context.Context, req LessonRecall) (LessonRecallResult, error) {
	repo := strings.ToLower(req.Repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LessonRecallResult{}, fmt.Errorf("store: recall lessons: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if existing, found, err := getRecallRunTx(ctx, tx, req.RunID); err != nil {
		return LessonRecallResult{}, err
	} else if found {
		return existing, nil
	}

	var outcome string
	var omitted int
	var chosen []lessons.Candidate

	if req.Skip {
		outcome = "skipped"
	} else {
		cands, err := loadActiveCandidatesTx(ctx, tx, repo)
		if err != nil {
			return LessonRecallResult{}, err
		}
		chosen, omitted = lessons.Select(cands, lessons.RunContext{DataClass: req.DataClass, Class: req.Class})
		if len(chosen) == 0 {
			outcome = "empty"
		} else {
			outcome = "served"
		}
	}

	tag, err := tx.Exec(ctx, `INSERT INTO lesson_recall_runs (run_id, room_id, repository, outcome, omitted)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (run_id) DO NOTHING`,
		req.RunID, req.RoomID, repo, outcome, omitted)
	if err != nil {
		return LessonRecallResult{}, fmt.Errorf("store: insert recall run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		existing, found, err := getRecallRunTx(ctx, tx, req.RunID)
		if err != nil {
			return LessonRecallResult{}, err
		}
		if !found {
			return LessonRecallResult{}, fmt.Errorf("store: recall run %s missing after conflict", req.RunID)
		}
		return existing, nil
	}

	var out []Lesson
	if len(chosen) > 0 {
		nums := make([]int32, len(chosen))
		for i, c := range chosen {
			nums[i] = int32(c.Number) //nolint:gosec // lesson numbers are positive bounded per-repo integers
			if _, err := tx.Exec(ctx, `INSERT INTO lesson_recalls (run_id, repository, number, version)
				VALUES ($1, $2, $3, $4)`, req.RunID, repo, c.Number, c.Version); err != nil {
				return LessonRecallResult{}, fmt.Errorf("store: insert lesson recall: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE lessons
			SET recall_count = recall_count + 1,
				first_recalled_at = coalesce(first_recalled_at, now()),
				last_recalled_at = now()
			WHERE repository = $1 AND number = ANY($2::integer[])`, repo, nums); err != nil {
			return LessonRecallResult{}, fmt.Errorf("store: update recall counters: %w", err)
		}
		out, err = getRecalledLessonsTx(ctx, tx, req.RunID)
		if err != nil {
			return LessonRecallResult{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return LessonRecallResult{}, fmt.Errorf("store: recall lessons commit: %w", err)
	}
	return LessonRecallResult{Outcome: outcome, Lessons: out, Omitted: omitted}, nil
}

func loadActiveCandidatesTx(ctx context.Context, tx pgx.Tx, repo string) ([]lessons.Candidate, error) {
	rows, err := tx.Query(ctx, `SELECT l.number, l.current_version, v.text, l.class, l.paths, l.data_class, l.updated_at
		FROM lessons l
		JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
		WHERE l.repository = $1 AND l.state = 'active'
		ORDER BY l.updated_at DESC, l.number DESC
		LIMIT $2`, repo, lessons.MaxOpenPerRepository)
	if err != nil {
		return nil, fmt.Errorf("store: load active lessons: %w", err)
	}
	defer rows.Close()

	var cands []lessons.Candidate
	for rows.Next() {
		var c lessons.Candidate
		if err := rows.Scan(&c.Number, &c.Version, &c.Text, &c.Class, &c.Paths, &c.DataClass, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan active lesson: %w", err)
		}
		if c.Paths == nil {
			c.Paths = []string{}
		}
		c.UpdatedAt = c.UpdatedAt.UTC()
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate active lessons: %w", err)
	}
	return cands, nil
}

func getRecallRunTx(ctx context.Context, tx pgx.Tx, runID string) (LessonRecallResult, bool, error) {
	var res LessonRecallResult
	err := tx.QueryRow(ctx, `SELECT outcome, omitted FROM lesson_recall_runs WHERE run_id = $1`, runID).
		Scan(&res.Outcome, &res.Omitted)
	if errors.Is(err, pgx.ErrNoRows) {
		return LessonRecallResult{}, false, nil
	}
	if err != nil {
		return LessonRecallResult{}, false, fmt.Errorf("store: get recall run %s: %w", runID, err)
	}
	ls, err := getRecalledLessonsTx(ctx, tx, runID)
	if err != nil {
		return LessonRecallResult{}, false, err
	}
	res.Lessons = ls
	return res, true, nil
}

func getRecalledLessonsTx(ctx context.Context, q lessonQuerier, runID string) ([]Lesson, error) {
	rows, err := q.Query(ctx, `SELECT `+lessonSelectCols+`
		FROM lesson_recalls r
		JOIN lessons l ON l.repository = r.repository AND l.number = r.number
		JOIN lesson_versions v ON v.repository = r.repository AND v.number = r.number AND v.version = r.version
		WHERE r.run_id = $1
		ORDER BY (v.class <> '') DESC, l.updated_at DESC, l.number DESC`, runID)
	if err != nil {
		return nil, fmt.Errorf("store: list recalled lessons for %s: %w", runID, err)
	}
	defer rows.Close()

	var out []Lesson
	for rows.Next() {
		l, err := scanLesson(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan recalled lesson: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate recalled lessons: %w", err)
	}
	return out, nil
}

// RoomLessons returns every recorded recall run for roomID in chronological order, each with
// the exact lesson versions recalled for that run.
func (s *Store) RoomLessons(ctx context.Context, roomID string) ([]LessonRecallRun, error) {
	runs, err := s.listRoomRecallRuns(ctx, roomID)
	if err != nil || len(runs) == 0 {
		return runs, err
	}
	runIDs := make([]string, len(runs))
	byRun := make(map[string]*LessonRecallRun, len(runs))
	for i := range runs {
		runIDs[i] = runs[i].RunID
		byRun[runs[i].RunID] = &runs[i]
	}

	rows, err := s.pool.Query(ctx, `SELECT r.run_id, `+lessonSelectCols+`
		FROM lesson_recalls r
		JOIN lessons l ON l.repository = r.repository AND l.number = r.number
		JOIN lesson_versions v ON v.repository = r.repository AND v.number = r.number AND v.version = r.version
		WHERE r.run_id = ANY($1::text[])
		ORDER BY (v.class <> '') DESC, l.updated_at DESC, l.number DESC`, runIDs)
	if err != nil {
		return nil, fmt.Errorf("store: list room lesson recalls: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var runID string
		l, err := scanLesson(withRoom{rows, &runID})
		if err != nil {
			return nil, fmt.Errorf("store: scan room lesson recall: %w", err)
		}
		if run := byRun[runID]; run != nil {
			run.Lessons = append(run.Lessons, l)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate room lesson recalls: %w", err)
	}
	return runs, nil
}

func (s *Store) listRoomRecallRuns(ctx context.Context, roomID string) ([]LessonRecallRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT run_id, outcome, omitted, at
		FROM lesson_recall_runs WHERE room_id = $1 ORDER BY at ASC, run_id ASC`, roomID)
	if err != nil {
		return nil, fmt.Errorf("store: list room recall runs: %w", err)
	}
	defer rows.Close()

	var runs []LessonRecallRun
	for rows.Next() {
		var r LessonRecallRun
		if err := rows.Scan(&r.RunID, &r.Outcome, &r.Omitted, &r.At); err != nil {
			return nil, fmt.Errorf("store: scan room recall run: %w", err)
		}
		r.At = r.At.UTC()
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate room recall runs: %w", err)
	}
	return runs, nil
}

// PurgeLessons deletes stopped and dismissed lessons whose state_at is at least 90 days before
// now, cascading their versions, actions, and recalls. Must be called as rooms_retention.
func (s *Store) PurgeLessons(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.UTC().Add(-90 * 24 * time.Hour)
	tag, err := s.pool.Exec(ctx, `DELETE FROM lessons WHERE state IN ('stopped', 'dismissed') AND state_at <= $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("store: purge lessons: %w", err)
	}
	return tag.RowsAffected(), nil
}
