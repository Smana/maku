// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RecDismissal is one maintainer's dismissal of a recommendation, with the evidence it saw.
type RecDismissal struct {
	Repository, Key, Actor string
	Evidence               []string
}

// DismissRecommendation appends d. The schema refuses a key or an evidence id outside their
// closed forms, so nothing a lesson, a check or a model wrote is stored here.
func (s *Store) DismissRecommendation(ctx context.Context, d RecDismissal) error {
	if _, err := s.pool.Exec(ctx, `INSERT INTO skill_rec_dismissals (repository, key, evidence, actor) VALUES ($1, $2, $3, $4)`,
		strings.ToLower(d.Repository), d.Key, d.Evidence, d.Actor); err != nil {
		return fmt.Errorf("store: dismiss recommendation: %w", err)
	}
	return nil
}

// RecDismissals is repository's newest dismissal per key, with Key and Evidence set.
func (s *Store) RecDismissals(ctx context.Context, repository string) ([]RecDismissal, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (key) key, evidence FROM skill_rec_dismissals
		WHERE repository = $1 ORDER BY key, dismissal_id DESC`, strings.ToLower(repository))
	if err != nil {
		return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
	}
	defer rows.Close()
	var out []RecDismissal
	for rows.Next() {
		var d RecDismissal
		if err := rows.Scan(&d.Key, &d.Evidence); err != nil {
			return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
	}
	return out, nil
}

// OutcomeCounts is one group's ended tasks (rooms, RC2) as the outcome line counts them (D41):
// merged (Verifying, or Done with a merged reason), merged with no run triggered by review or ci,
// with a first reviewer verdict (approve or changes, RC7), and that verdict approve.
type OutcomeCounts struct{ Tasks, Merged, Clean, Reviewed, Approved int }

// SkillOutcome is one skill's two groups: the ended tasks in which a run loaded it, and those
// offered it in which none did.
type SkillOutcome struct{ Loaded, NotLoaded OutcomeCounts }

// forkPointSQL is room_id's fork point; its predicate is the events_forked_from index's, verbatim.
// It reads r.room_id, the enclosing query's column.
const forkPointSQL = `SELECT coalesce(max(CASE WHEN payload->>'seq' ~ '^[0-9]{1,18}$' THEN (payload->>'seq')::bigint END), 0)
				FROM events WHERE room_id = r.room_id AND type = 'state_changed' AND payload->>'kind' = 'forked_from'`

// skillOutcomesSQL folds, per skill, every room of the repository with a pin since $2 offering it,
// in SQL, so no room is cut. The facts are the room's last task facts, read with the
// events_task_facts index's predicate verbatim (lastTaskStateSQL), above the room's fork point as
// LastTaskState is: a fork's copied prefix holds its source's task, which the source counts
// already. The fork point is the seq the room's own forked_from record names, the highest such seq
// in its log (a fork of a fork copies its source's record, at a lower seq naming a lower point); 0
// for a room that is no fork; read once per room, through events_forked_from. Facts whose phase is
// not a string, or whose runs are not an array, count as not ended, as facts that do not decode.
const skillOutcomesSQL = `
		WITH offers AS (
			SELECT p.room_id, e.name,
			       bool_or(EXISTS (SELECT 1 FROM skill_loads l WHERE l.run_id = p.run_id AND l.name = e.name AND l.outcome = 'served')) AS loaded
			FROM skill_pins p JOIN skill_pin_entries e ON e.run_id = p.run_id
			WHERE p.repository = $1 AND p.at >= $2 AND e.offered
			GROUP BY p.room_id, e.name),
		forks AS (
			SELECT r.room_id, (` + forkPointSQL + `) AS after
			FROM (SELECT DISTINCT room_id FROM offers) r
			WHERE ` + publicRoomOf + `r.room_id` + publicRoomEnd + `),
		facts AS (
			SELECT f.room_id, t.payload,
			       CASE WHEN jsonb_typeof(t.payload->'runs') = 'array' THEN t.payload->'runs' ELSE '[]'::jsonb END AS runs
			FROM forks f
			JOIN LATERAL (SELECT payload FROM events
				WHERE room_id = f.room_id AND type = 'state_changed' AND payload->>'kind' = 'task' AND seq > f.after
				ORDER BY seq DESC LIMIT 1) t ON true
			WHERE jsonb_typeof(t.payload->'phase') = 'string'
			  AND coalesce(jsonb_typeof(t.payload->'runs'), 'null') IN ('array', 'null')
			  AND t.payload->>'phase' IN ('Done', 'Verifying', 'Escalated', 'Closed', 'Stopped', 'Reverted', 'NoOp', 'Rejected')),
		tasks AS (
			SELECT room_id,
			       (payload->>'phase' = 'Verifying' OR (payload->>'phase' = 'Done'
			        AND coalesce(payload->>'reason', '') IN ('merged', 'merged_verified', 'merged_unverified'))) AS merged,
			       EXISTS (SELECT 1 FROM jsonb_array_elements(runs) r WHERE r->>'trigger' IN ('review', 'ci')) AS revised,
			       (SELECT r->>'verdict' FROM jsonb_array_elements(runs) WITH ORDINALITY x(r, i)
			        WHERE r->>'role' = 'reviewer' AND r->>'verdict' IN ('approve', 'changes') ORDER BY i LIMIT 1) AS first_review
			FROM facts)
		SELECT o.name, o.loaded, count(*),
		       count(*) FILTER (WHERE t.merged),
		       count(*) FILTER (WHERE t.merged AND NOT t.revised),
		       count(*) FILTER (WHERE t.first_review IS NOT NULL),
		       count(*) FILTER (WHERE t.first_review = 'approve')
		FROM offers o JOIN tasks t USING (room_id)
		GROUP BY o.name, o.loaded`

// SkillOutcomes is, per skill offered by a pin of repository since since, the outcome counts of
// the ended tasks of the public rooms holding such a pin (an internal room's feed no card: C1):
// each room counts once per skill, in Loaded when any of its runs had a served load of it. A skill
// with no ended task has no entry.
func (s *Store) SkillOutcomes(ctx context.Context, repository string, since time.Time) (map[string]SkillOutcome, error) {
	rows, err := s.pool.Query(ctx, skillOutcomesSQL, strings.ToLower(repository), since)
	if err != nil {
		return nil, fmt.Errorf("store: skill outcomes: %w", err)
	}
	defer rows.Close()
	out := map[string]SkillOutcome{}
	for rows.Next() {
		var name string
		var loaded bool
		var c OutcomeCounts
		if err := rows.Scan(&name, &loaded, &c.Tasks, &c.Merged, &c.Clean, &c.Reviewed, &c.Approved); err != nil {
			return nil, fmt.Errorf("store: skill outcomes: %w", err)
		}
		o := out[name]
		if loaded {
			o.Loaded = c
		} else {
			o.NotLoaded = c
		}
		out[name] = o
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: skill outcomes: %w", err)
	}
	return out, nil
}

// RecCard is one stored Find more card: its pass, place, strings and evidence ids.
type RecCard struct {
	Pass       int64
	Ordinal    int
	Suggestion string
	Why        string
	Evidence   []string
	At         time.Time
}

// ErrRecPassRate is a pass refused: one ran for the repository within the hour, or the day's cap
// over every repository is reached.
var ErrRecPassRate = errors.New("store: a recommendation pass ran within the hour")

// BeginRecPass records a pass by actor on repository at now unless one ran there within the hour
// before now or daily passes ran on now's UTC day; a refusal returns ErrRecPassRate and when the
// next may run. Taken under a transaction-scoped advisory lock, so two clicks make one pass. now is
// the caller's clock, used for both bounds.
func (s *Store) BeginRecPass(ctx context.Context, repository, actor string, daily int, now time.Time) (int64, time.Time, error) {
	repo, now := strings.ToLower(repository), now.UTC()
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	fail := func(err error) (int64, time.Time, error) {
		return 0, time.Time{}, fmt.Errorf("store: begin recommendation pass: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// One key for every repository on purpose: passes are human-paced, and the daily cap is global.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('skill_rec_passes'))`); err != nil {
		return fail(err)
	}
	var last *time.Time
	var today int
	if err := tx.QueryRow(ctx, `SELECT (SELECT max(at) FROM skill_rec_passes WHERE repository = $1),
		(SELECT count(*) FROM skill_rec_passes WHERE at >= $2)`, repo, dayStart).Scan(&last, &today); err != nil {
		return fail(err)
	}
	if last != nil && now.Sub(*last) < time.Hour {
		return 0, last.UTC().Add(time.Hour), ErrRecPassRate
	}
	if today >= daily {
		return 0, dayStart.Add(24 * time.Hour), ErrRecPassRate
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO skill_rec_passes (repository, actor, at) VALUES ($1, $2, $3) RETURNING pass_id`,
		repo, actor, now).Scan(&id); err != nil {
		return fail(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(err)
	}
	return id, time.Time{}, nil
}

// FinishRecPass records the pass's outcome, its tokens and its cards (at most 5), in one
// transaction. The schema refuses an evidence id outside its closed forms.
func (s *Store) FinishRecPass(ctx context.Context, passID int64, outcome string, promptTokens, completionTokens int, cards []RecCard) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: finish recommendation pass: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO skill_rec_results (pass_id, outcome, prompt_tokens, completion_tokens) VALUES ($1, $2, $3, $4)`,
		passID, outcome, promptTokens, completionTokens); err != nil {
		return fmt.Errorf("store: finish recommendation pass: %w", err)
	}
	for _, c := range cards {
		if _, err := tx.Exec(ctx, `INSERT INTO skill_rec_cards (pass_id, ordinal, suggestion, why, evidence) VALUES ($1, $2, $3, $4, $5)`,
			passID, c.Ordinal, c.Suggestion, c.Why, c.Evidence); err != nil {
			return fmt.Errorf("store: finish recommendation pass: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: finish recommendation pass: %w", err)
	}
	return nil
}

// LatestRecCards is the cards of repository's newest ok pass since since.
func (s *Store) LatestRecCards(ctx context.Context, repository string, since time.Time) ([]RecCard, error) {
	rows, err := s.pool.Query(ctx, `
		WITH p AS (SELECT p.pass_id, p.at FROM skill_rec_passes p JOIN skill_rec_results r USING (pass_id)
			WHERE p.repository = $1 AND p.at >= $2 AND r.outcome = 'ok' ORDER BY p.at DESC, p.pass_id DESC LIMIT 1)
		SELECT c.pass_id, c.ordinal, c.suggestion, c.why, c.evidence, p.at
		FROM skill_rec_cards c JOIN p USING (pass_id) ORDER BY c.ordinal`, strings.ToLower(repository), since)
	if err != nil {
		return nil, fmt.Errorf("store: recommendation cards: %w", err)
	}
	defer rows.Close()
	var out []RecCard
	for rows.Next() {
		var c RecCard
		if err := rows.Scan(&c.Pass, &c.Ordinal, &c.Suggestion, &c.Why, &c.Evidence, &c.At); err != nil {
			return nil, fmt.Errorf("store: recommendation cards: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: recommendation cards: %w", err)
	}
	return out, nil
}

// LastRecPass is when repository's newest pass began, whatever its outcome, and whether there is one.
func (s *Store) LastRecPass(ctx context.Context, repository string) (time.Time, bool, error) {
	var at *time.Time
	if err := s.pool.QueryRow(ctx, `SELECT max(at) FROM skill_rec_passes WHERE repository = $1`,
		strings.ToLower(repository)).Scan(&at); err != nil {
		return time.Time{}, false, fmt.Errorf("store: last recommendation pass: %w", err)
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	return *at, true, nil
}

// recPassRetention is how long a Find more pass, its result and its cards are kept.
const recPassRetention = 90 * 24 * time.Hour

// PurgeRecPasses deletes passes older than 90 days before now; their results and cards go with
// them (ON DELETE CASCADE). Must be called as rooms_retention, whose policy holds the same bound.
func (s *Store) PurgeRecPasses(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM skill_rec_passes WHERE at < $1`, now.UTC().Add(-recPassRetention))
	if err != nil {
		return 0, fmt.Errorf("store: purge recommendation passes: %w", err)
	}
	return tag.RowsAffected(), nil
}

// VerdictRow is one reviewer's verdict as Find more reads it.
type VerdictRow struct{ Room, Verdict, Text string }

// publicRoomOf, then a room id column, then publicRoomEnd, holds for a room whose Open record,
// the Room controller's seq-1 append (broker:room, origin seq 1; a fork carries its source's, as
// it carries its class), names the public data class. A room with no such record fails closed: its
// class is unknown (C1). Every evidence read that feeds a card or Find more holds to it. The
// predicate is the unique (room_id, origin_client, origin_seq) key's, one index probe per room.
const (
	publicRoomOf  = `EXISTS (SELECT 1 FROM events o WHERE o.room_id = `
	publicRoomEnd = `
			AND o.origin_client = 'broker:room' AND o.origin_seq = 1 AND o.origin = 'broker'
			AND o.type = 'state_changed' AND o.payload->>'kind' = 'room_phase' AND o.payload->>'dataClass' = 'public')`
	// publicRoomSQL is the check on e.room_id.
	publicRoomSQL = publicRoomOf + `e.room_id` + publicRoomEnd
)

// RecentVerdicts is the review verdicts agents' reviewer runs wrote through room_verdict (origin
// client, the run's own tools scope, as agentVerdicts reads them) since since, in rooms with a pin
// of repository since since whose data class is public (an internal room's never leave: C1);
// newest first, at most limit, each text cut to 280 characters (BuildInput re-cuts it to bytes).
func (s *Store) RecentVerdicts(ctx context.Context, repository string, since time.Time, limit int) ([]VerdictRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.room_id, coalesce(e.payload->>'verdict', ''), left(coalesce(e.payload->>'text', ''), 280)
		FROM events e
		WHERE e.type = 'message' AND e.actor_kind = 'agent' AND e.actor_role = 'reviewer'
		  AND e.payload->>'kind' = 'review_verdict'
		  AND e.origin = 'client' AND e.origin_client = 'agent:' || e.run_id || ':tools'
		  AND e.ts >= $2
		  AND e.room_id IN (SELECT room_id FROM skill_pins WHERE repository = $1 AND at >= $2)
		  AND `+publicRoomSQL+`
		ORDER BY e.ts DESC, e.room_id, e.seq DESC LIMIT $3`, strings.ToLower(repository), since, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent verdicts: %w", err)
	}
	defer rows.Close()
	var out []VerdictRow
	for rows.Next() {
		var v VerdictRow
		if err := rows.Scan(&v.Room, &v.Verdict, &v.Text); err != nil {
			return nil, fmt.Errorf("store: recent verdicts: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: recent verdicts: %w", err)
	}
	return out, nil
}
