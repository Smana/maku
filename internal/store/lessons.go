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

// ErrLessonVersionConflict reports an edit whose expectedVersion no longer matches current_version.
var ErrLessonVersionConflict = errors.New("lesson version conflict")

// LessonEdit holds the fields of an existing lesson that a maintainer edit may update.
// Nil fields leave the corresponding field of the current version unchanged.
type LessonEdit struct {
	Text   *string
	Class  *string
	Paths  *[]string
	Author string
}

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

// LessonVote is one "not relevant here" vote recorded in the lesson's current vote epoch.
type LessonVote struct {
	Actor  string
	RoomID string
	At     time.Time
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
	FirstRecalledAt  *time.Time
	LastRecalledAt   *time.Time
	NotRelevantCount int
	CodifyPR         *int
	Votes            []LessonVote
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
	l.origin, v.author, v.source_url, v.paths, l.recall_count, l.first_recalled_at, l.last_recalled_at,
	l.not_relevant_count, l.codify_pr, l.created_at, l.updated_at`

func scanLesson(row pgx.Row) (Lesson, error) {
	var l Lesson
	var state string
	err := row.Scan(
		&l.Repository, &l.Number, &l.Version, &state, &l.Text, &l.Class, &l.DataClass,
		&l.Origin, &l.TaughtBy, &l.SourceURL, &l.Paths, &l.RecallCount, &l.FirstRecalledAt, &l.LastRecalledAt,
		&l.NotRelevantCount, &l.CodifyPR, &l.CreatedAt, &l.UpdatedAt,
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
	if l.FirstRecalledAt != nil {
		t := l.FirstRecalledAt.UTC()
		l.FirstRecalledAt = &t
	}
	if l.LastRecalledAt != nil {
		t := l.LastRecalledAt.UTC()
		l.LastRecalledAt = &t
	}
	return l, nil
}

// TeachLesson inserts a new lesson at version 1 with its teach action under a per-repository
// advisory lock, assigning the next per-repository number and enforcing MaxOpenPerRepository.
func (s *Store) TeachLesson(ctx context.Context, in LessonInput) (Lesson, error) {
	l, _, err := s.TeachLessonOnce(ctx, in)
	return l, err
}

// TeachLessonOnce inserts a new lesson at version 1 with its teach action under a per-repository
// advisory lock, deduplicating taught lessons with a non-empty SourceURL against version 1 rows
// for the same repository. The boolean reports whether a new lesson was created.
func (s *Store) TeachLessonOnce(ctx context.Context, in LessonInput) (Lesson, bool, error) {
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
		return Lesson{}, false, fmt.Errorf("store: teach lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('lessons:' || $1))`, repo); err != nil {
		return Lesson{}, false, fmt.Errorf("store: teach lesson lock: %w", err)
	}

	if in.SourceURL != "" && origin == "taught" {
		var existingNumber int
		err := tx.QueryRow(ctx, `SELECT l.number
			FROM lessons l
			JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = 1
			WHERE l.repository = $1 AND l.origin = 'taught' AND v.source_url = $2
			ORDER BY l.number ASC
			LIMIT 1`, repo, in.SourceURL).Scan(&existingNumber)
		if err == nil {
			out, gerr := getLessonQ(ctx, tx, repo, existingNumber)
			if gerr != nil {
				return Lesson{}, false, gerr
			}
			return out, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Lesson{}, false, fmt.Errorf("store: check existing lesson by source: %w", err)
		}
	}

	var openCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM lessons WHERE repository = $1 AND state NOT IN ('codified', 'dismissed')`,
		repo).Scan(&openCount); err != nil {
		return Lesson{}, false, fmt.Errorf("store: count open lessons: %w", err)
	}
	if openCount >= lessons.MaxOpenPerRepository {
		return Lesson{}, false, &lessons.RefusedError{
			Code:   lessons.LimitReached,
			Detail: fmt.Sprintf("%d open lessons (limit %d)", openCount, lessons.MaxOpenPerRepository),
		}
	}

	var number int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(number), 0) + 1 FROM lessons WHERE repository = $1`, repo).Scan(&number); err != nil {
		return Lesson{}, false, fmt.Errorf("store: next lesson number: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO lessons (repository, number, state, state_at, data_class, origin, current_version, class, paths)
		VALUES ($1, $2, $3, now(), $4, $5, 1, $6, $7)`,
		repo, number, string(state), dataClass, origin, in.Class, paths); err != nil {
		return Lesson{}, false, fmt.Errorf("store: insert lesson: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_versions (repository, number, version, text, author, source_url, class, paths)
		VALUES ($1, $2, 1, $3, $4, $5, $6, $7)`,
		repo, number, in.Text, in.Author, in.SourceURL, in.Class, paths); err != nil {
		return Lesson{}, false, fmt.Errorf("store: insert lesson version: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
		VALUES ($1, $2, $3, $4)`,
		repo, number, string(lessons.Teach), in.Author); err != nil {
		return Lesson{}, false, fmt.Errorf("store: insert lesson action: %w", err)
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, false, fmt.Errorf("store: teach lesson commit: %w", err)
	}
	return out, true, nil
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
	ls := []Lesson{l}
	if err := loadVotesForRepo(ctx, q, repo, ls); err != nil {
		return Lesson{}, err
	}
	return ls[0], nil
}

func loadVotesForRepo(ctx context.Context, q lessonQuerier, repo string, out []Lesson) error {
	if len(out) == 0 {
		return nil
	}
	nums := make([]int32, len(out))
	byNum := make(map[int]*Lesson, len(out))
	for i := range out {
		nums[i] = int32(out[i].Number) //nolint:gosec // lesson numbers are positive bounded per-repo integers
		out[i].Votes = []LessonVote{}
		byNum[out[i].Number] = &out[i]
	}
	rows, err := q.Query(ctx, `SELECT lv.number, lv.actor, lv.room_id, lv.at
		FROM lesson_votes lv
		JOIN lessons l ON l.repository = lv.repository AND l.number = lv.number AND l.vote_epoch = lv.vote_epoch
		WHERE lv.repository = $1 AND lv.number = ANY($2::integer[])
		ORDER BY lv.at ASC, lv.actor ASC`, repo, nums)
	if err != nil {
		return fmt.Errorf("store: load lesson votes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var num int
		var v LessonVote
		if err := rows.Scan(&num, &v.Actor, &v.RoomID, &v.At); err != nil {
			return fmt.Errorf("store: scan lesson vote: %w", err)
		}
		v.At = v.At.UTC()
		if l := byNum[num]; l != nil {
			l.Votes = append(l.Votes, v)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate lesson votes: %w", err)
	}
	return nil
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
	rows.Close()
	if err := loadVotesForRepo(ctx, s.pool, repo, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EditLesson creates version expectedVersion+1 of repository lesson number with optimistic
// concurrency, returning ErrLessonVersionConflict if current_version no longer matches.
func (s *Store) EditLesson(ctx context.Context, repository string, number, expectedVersion int, in LessonEdit) (Lesson, error) {
	repo := strings.ToLower(repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lesson{}, fmt.Errorf("store: edit lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var stateStr string
	var currentVersion int
	var curText, curClass, curSourceURL string
	var curPaths []string
	err = tx.QueryRow(ctx, `SELECT l.state, l.current_version, v.text, v.class, v.paths, v.source_url
		FROM lessons l
		JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
		WHERE l.repository = $1 AND l.number = $2
		FOR UPDATE OF l`, repo, number).
		Scan(&stateStr, &currentVersion, &curText, &curClass, &curPaths, &curSourceURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, fmt.Errorf("store: edit lesson %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("store: lock lesson %s#%d: %w", repo, number, err)
	}
	if currentVersion != expectedVersion {
		return Lesson{}, fmt.Errorf("store: edit lesson %s#%d v%d: %w", repo, number, expectedVersion, ErrLessonVersionConflict)
	}
	state := lessons.State(stateStr)
	if state == lessons.Codified || state == lessons.Dismissed {
		return Lesson{}, &lessons.RefusedError{
			Code:   lessons.BadTransition,
			Detail: fmt.Sprintf("cannot edit a %s lesson", state),
		}
	}

	newText := curText
	if in.Text != nil {
		newText = *in.Text
	}
	newClass := curClass
	if in.Class != nil {
		newClass = *in.Class
	}
	newPaths := curPaths
	if in.Paths != nil {
		newPaths = *in.Paths
	}
	if newPaths == nil {
		newPaths = []string{}
	}

	tag, err := tx.Exec(ctx, `UPDATE lessons
		SET current_version = current_version + 1, class = $4, paths = $5, updated_at = now()
		WHERE repository = $1 AND number = $2 AND current_version = $3`,
		repo, number, expectedVersion, newClass, newPaths)
	if err != nil {
		return Lesson{}, fmt.Errorf("store: update lesson %s#%d: %w", repo, number, err)
	}
	if tag.RowsAffected() == 0 {
		return Lesson{}, fmt.Errorf("store: edit lesson %s#%d v%d: %w", repo, number, expectedVersion, ErrLessonVersionConflict)
	}

	nextVersion := expectedVersion + 1
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_versions (repository, number, version, text, author, source_url, class, paths)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		repo, number, nextVersion, newText, in.Author, curSourceURL, newClass, newPaths); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson version: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
		VALUES ($1, $2, $3, $4)`,
		repo, number, string(lessons.Edit), in.Author); err != nil {
		return Lesson{}, fmt.Errorf("store: insert lesson edit action: %w", err)
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, fmt.Errorf("store: edit lesson commit: %w", err)
	}
	return out, nil
}

// ActOnLesson applies a typed action to repository lesson number, recording an audit row in
// lesson_actions in the same transaction.
func (s *Store) ActOnLesson(ctx context.Context, repository string, number int, a LessonActorAction) (Lesson, error) {
	l, _, err := s.ActOnLessonOnce(ctx, repository, number, a)
	return l, err
}

// ActOnLessonOnce applies a typed action to repository lesson number, recording an audit row in
// lesson_actions in the same transaction. The boolean reports whether a new action was recorded
// (false when a duplicate not_relevant vote from the same actor in the current vote epoch is a
// no-op).
func (s *Store) ActOnLessonOnce(ctx context.Context, repository string, number int, a LessonActorAction) (Lesson, bool, error) {
	repo := strings.ToLower(repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lesson{}, false, fmt.Errorf("store: act on lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentStr string
	var voteEpoch int
	err = tx.QueryRow(ctx, `SELECT state, vote_epoch FROM lessons WHERE repository = $1 AND number = $2 FOR UPDATE`, repo, number).
		Scan(&currentStr, &voteEpoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, false, fmt.Errorf("store: act on lesson %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return Lesson{}, false, fmt.Errorf("store: lock lesson %s#%d: %w", repo, number, err)
	}
	current := lessons.State(currentStr)

	if a.Action == lessons.NotRelevant {
		tag, err := tx.Exec(ctx, `INSERT INTO lesson_votes (repository, number, vote_epoch, actor, room_id)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
			repo, number, voteEpoch, a.Actor, a.RoomID)
		if err != nil {
			return Lesson{}, false, fmt.Errorf("store: insert lesson vote: %w", err)
		}
		if tag.RowsAffected() == 0 {
			out, err := getLessonQ(ctx, tx, repo, number)
			if err != nil {
				return Lesson{}, false, err
			}
			return out, false, nil
		}
		var voteCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM lesson_votes
			WHERE repository = $1 AND number = $2 AND vote_epoch = $3`,
			repo, number, voteEpoch).Scan(&voteCount); err != nil {
			return Lesson{}, false, fmt.Errorf("store: count lesson votes: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE lessons SET not_relevant_count = $3
			WHERE repository = $1 AND number = $2`, repo, number, voteCount); err != nil {
			return Lesson{}, false, fmt.Errorf("store: update not_relevant_count: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor, room_id, run_id)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			repo, number, string(lessons.NotRelevant), a.Actor, a.RoomID, a.RunID); err != nil {
			return Lesson{}, false, fmt.Errorf("store: insert lesson action: %w", err)
		}
		if voteCount >= 3 && current == lessons.Active {
			next, err := lessons.Transition(current, lessons.Suspend)
			if err != nil {
				return Lesson{}, false, &lessons.RefusedError{
					Code:   lessons.BadTransition,
					Detail: fmt.Sprintf("cannot %s a %s lesson", lessons.Suspend, current),
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE lessons SET state = $3, state_at = now()
				WHERE repository = $1 AND number = $2`, repo, number, string(next)); err != nil {
				return Lesson{}, false, fmt.Errorf("store: suspend lesson: %w", err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor, room_id, run_id)
				VALUES ($1, $2, $3, $4, $5, $6)`,
				repo, number, string(lessons.Suspend), a.Actor, a.RoomID, a.RunID); err != nil {
				return Lesson{}, false, fmt.Errorf("store: insert suspend action: %w", err)
			}
		}
	} else {
		next, err := lessons.Transition(current, a.Action)
		if err != nil {
			return Lesson{}, false, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: fmt.Sprintf("cannot %s a %s lesson", a.Action, current),
			}
		}
		if a.Action == lessons.Resume {
			if _, err := tx.Exec(ctx, `UPDATE lessons
				SET state = $3, state_at = now(), not_relevant_count = 0, vote_epoch = vote_epoch + 1
				WHERE repository = $1 AND number = $2`, repo, number, string(next)); err != nil {
				return Lesson{}, false, fmt.Errorf("store: resume lesson: %w", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE lessons SET state = $3, state_at = now()
				WHERE repository = $1 AND number = $2`, repo, number, string(next)); err != nil {
				return Lesson{}, false, fmt.Errorf("store: update lesson state: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor, room_id, run_id)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			repo, number, string(a.Action), a.Actor, a.RoomID, a.RunID); err != nil {
			return Lesson{}, false, fmt.Errorf("store: insert lesson action: %w", err)
		}
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, false, fmt.Errorf("store: act on lesson commit: %w", err)
	}
	return out, true, nil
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

// LatestOmittedRecallRun returns the omitted count from the most recent recall run for
// repository, or 0 when no recall run has been recorded.
func (s *Store) LatestOmittedRecallRun(ctx context.Context, repository string) (int, error) {
	var omitted int
	err := s.pool.QueryRow(ctx, `SELECT omitted FROM lesson_recall_runs
		WHERE repository = $1
		ORDER BY at DESC, run_id DESC
		LIMIT 1`, strings.ToLower(repository)).Scan(&omitted)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: latest omitted recall run: %w", err)
	}
	return omitted, nil
}

// SetCodifyPR records the open pull request number for an active lesson being codified,
// replacing any other: a maintainer's codify supersedes.
func (s *Store) SetCodifyPR(ctx context.Context, repository string, number, pr int) error {
	return s.setCodifyPR(ctx, repository, number, pr, false)
}

// SetCodifyPROnce is SetCodifyPR that never takes a lesson over (ruling R9): a lesson another pull
// request already codifies is refused with lessons.BadTransition, under the same row lock as the
// write, and the same pull request again is a no-op.
func (s *Store) SetCodifyPROnce(ctx context.Context, repository string, number, pr int) error {
	return s.setCodifyPR(ctx, repository, number, pr, true)
}

func (s *Store) setCodifyPR(ctx context.Context, repository string, number, pr int, once bool) error {
	if pr < 1 {
		return fmt.Errorf("store: set codify pr %s#%d: pr must be >= 1", strings.ToLower(repository), number)
	}
	repo := strings.ToLower(repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: set codify pr: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var stateStr string
	var current *int
	err = tx.QueryRow(ctx, `SELECT state, codify_pr FROM lessons WHERE repository = $1 AND number = $2 FOR UPDATE`, repo, number).Scan(&stateStr, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("store: set codify pr %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return fmt.Errorf("store: lock lesson %s#%d: %w", repo, number, err)
	}
	if lessons.State(stateStr) != lessons.Active {
		return &lessons.RefusedError{
			Code:   lessons.BadTransition,
			Detail: fmt.Sprintf("cannot codify a %s lesson", stateStr),
		}
	}
	if once && current != nil && *current != pr {
		return &lessons.RefusedError{
			Code:   lessons.BadTransition,
			Detail: fmt.Sprintf("already being codified by #%d", *current),
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE lessons SET codify_pr = $3 WHERE repository = $1 AND number = $2`, repo, number, pr); err != nil {
		return fmt.Errorf("store: update codify pr: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: set codify pr commit: %w", err)
	}
	return nil
}

// CodifyingLessons returns all active lessons with an open codify pull request across all
// repositories, ordered deterministically by repository and lesson number.
func (s *Store) CodifyingLessons(ctx context.Context) ([]Lesson, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+lessonSelectCols+`
		FROM lessons l
		JOIN lesson_versions v ON v.repository = l.repository AND v.number = l.number AND v.version = l.current_version
		WHERE l.codify_pr IS NOT NULL AND l.state = 'active'
		ORDER BY l.repository ASC, l.number ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list codifying lessons: %w", err)
	}
	defer rows.Close()

	var out []Lesson
	for rows.Next() {
		l, err := scanLesson(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan codifying lesson: %w", err)
		}
		l.Votes = []LessonVote{}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list codifying lessons: %w", err)
	}
	return out, nil
}

// FinishCodify completes a codify pull request: when merged is true, an active lesson moves
// to codified with a codify audit action while keeping codify_pr; when merged is false,
// codify_pr is cleared and the lesson remains active.
func (s *Store) FinishCodify(ctx context.Context, repository string, number int, merged bool) (Lesson, error) {
	repo := strings.ToLower(repository)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lesson{}, fmt.Errorf("store: finish codify: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var stateStr string
	err = tx.QueryRow(ctx, `SELECT state FROM lessons WHERE repository = $1 AND number = $2 FOR UPDATE`, repo, number).Scan(&stateStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, fmt.Errorf("store: finish codify %s#%d: %w", repo, number, ErrNoLesson)
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("store: lock lesson %s#%d: %w", repo, number, err)
	}
	current := lessons.State(stateStr)

	if merged {
		next, err := lessons.Transition(current, lessons.Codify)
		if err != nil {
			return Lesson{}, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: fmt.Sprintf("cannot %s a %s lesson", lessons.Codify, current),
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE lessons SET state = $3, state_at = now()
			WHERE repository = $1 AND number = $2`, repo, number, string(next)); err != nil {
			return Lesson{}, fmt.Errorf("store: codify lesson: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
			VALUES ($1, $2, $3, 'system:factory')`,
			repo, number, string(lessons.Codify)); err != nil {
			return Lesson{}, fmt.Errorf("store: insert codify action: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE lessons SET codify_pr = NULL WHERE repository = $1 AND number = $2`, repo, number); err != nil {
			return Lesson{}, fmt.Errorf("store: clear codify pr: %w", err)
		}
	}

	out, err := getLessonQ(ctx, tx, repo, number)
	if err != nil {
		return Lesson{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Lesson{}, fmt.Errorf("store: finish codify commit: %w", err)
	}
	return out, nil
}

// MarkDormantLessons moves active lessons unused for at least 90 days before now (measured
// from the later of last_recalled_at/created_at and state_at) to dormant and records a dormant
// action per lesson. Must be called as rooms_retention.
func (s *Store) MarkDormantLessons(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.UTC().Add(-90 * 24 * time.Hour)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: mark dormant lessons: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `UPDATE lessons
		SET state = 'dormant', state_at = now()
		WHERE state = 'active' AND GREATEST(COALESCE(last_recalled_at, created_at), state_at) <= $1
		RETURNING repository, number`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("store: update dormant lessons: %w", err)
	}
	type movedLesson struct {
		repo   string
		number int
	}
	var moved []movedLesson
	for rows.Next() {
		var m movedLesson
		if err := rows.Scan(&m.repo, &m.number); err != nil {
			rows.Close()
			return 0, fmt.Errorf("store: scan dormant lesson: %w", err)
		}
		moved = append(moved, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("store: iterate dormant lessons: %w", err)
	}
	rows.Close()

	if len(moved) > 0 {
		repos := make([]string, len(moved))
		nums := make([]int32, len(moved))
		for i, m := range moved {
			repos[i] = m.repo
			nums[i] = int32(m.number) //nolint:gosec // lesson numbers are positive bounded per-repo integers
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lesson_actions (repository, number, action, actor)
			SELECT r, n, 'dormant', 'system:retention'
			FROM UNNEST($1::text[], $2::integer[]) AS t(r, n)`, repos, nums); err != nil {
			return 0, fmt.Errorf("store: insert dormant actions: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: mark dormant lessons commit: %w", err)
	}
	return int64(len(moved)), nil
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
