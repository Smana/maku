// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// tipRetention is how long a tip is kept after its last change.
const tipRetention = 90 * 24 * time.Hour

// maxIgnored is how often a tip shows at a start with no answer before it stays in the bell.
const maxIgnored = 2

// Tip is one catalogue entry offered to one person for one repository.
type Tip struct {
	Principal, Repository, Entry, Pain string
	RoomID                             string // the task it came from; empty once dismissed
	State                              string // open, used or dismissed
	Kept                               bool   // the person asked for it at their next start
	Fresh                              bool   // not shown since the pain last came (governs AtStart)
	Seen                               bool   // opened in the bell since the pain last came
	Shown                              int    // times shown at a start with no answer
	UpdatedAt                          time.Time
}

// AtStart reports whether the next start on the repository shows it.
func (t Tip) AtStart() bool { return t.State == "open" && (t.Kept || t.Fresh && t.Shown < maxIgnored) }

// AdvicePrefs are one person's two switches.
type AdvicePrefs struct{ Ask, Start bool }

// AdviceAnswer is what one person said about one task, "" while they have not, or "stopped" when Maku knew;
// and the tip the task brought them.
type AdviceAnswer struct{ Answer, Entry string }

// AdviceDigest holds aggregate-only recommendations counts for one repository over a window.
// It never carries principals, user names, room ids, or free text.
type AdviceDigest struct {
	Answers       map[string]int
	TipsOffered   int
	TipsUsed      int
	TipsKept      int
	TipsDismissed int
	FixesSent     int
}

// AdviceDigest aggregates answer counts (by pain kind), tip counts, and fixes sent for one
// repository since since. It selects only aggregate counts — never principals, user names, or
// room ids.
func (s *Store) AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (AdviceDigest, error) {
	out := AdviceDigest{Answers: map[string]int{}}
	if len(roomIDs) > 0 {
		rows, err := s.pool.Query(ctx, `SELECT answer, COUNT(*) FROM advice_answers
			WHERE room_id = ANY($1) AND asked_at >= $2 AND answer <> ''
			GROUP BY answer`, roomIDs, since.UTC())
		if err != nil {
			return AdviceDigest{}, fmt.Errorf("store: advice digest answers: %w", err)
		}
		for rows.Next() {
			var ans string
			var n int
			if err := rows.Scan(&ans, &n); err != nil {
				rows.Close()
				return AdviceDigest{}, fmt.Errorf("store: advice digest answers scan: %w", err)
			}
			out.Answers[ans] = n
		}
		if err := rows.Err(); err != nil {
			return AdviceDigest{}, fmt.Errorf("store: advice digest answers: %w", err)
		}
	}
	repo := strings.ToLower(repository)
	sinceUTC := since.UTC()
	err := s.pool.QueryRow(ctx, `SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE state = 'used'),
			COUNT(*) FILTER (WHERE kept),
			COUNT(*) FILTER (WHERE state = 'dismissed')
		FROM advice_tips
		WHERE repository = $1 AND updated_at >= $2`, repo, sinceUTC).
		Scan(&out.TipsOffered, &out.TipsUsed, &out.TipsKept, &out.TipsDismissed)
	if err != nil {
		return AdviceDigest{}, fmt.Errorf("store: advice digest tips: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)
		FROM advice_fixes
		WHERE repository = $1 AND sent_at IS NOT NULL AND sent_at >= $2`, repo, sinceUTC).
		Scan(&out.FixesSent); err != nil {
		return AdviceDigest{}, fmt.Errorf("store: advice digest fixes: %w", err)
	}
	return out, nil
}

// AskAdvice records that principal was asked about room. True the first time.
func (s *Store) AskAdvice(ctx context.Context, principal, room string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO advice_answers (room_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`, room, principal)
	if err != nil {
		return false, fmt.Errorf("store: ask advice: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// DMEvery is how long a person goes without a second question by private message.
const DMEvery = 24 * time.Hour

// errDMNotClaimed rolls back ClaimAdviceDM's lock row when the message is refused.
var errDMNotClaimed = errors.New("advice message not claimed")

// ClaimAdviceDM records that principal is asked about room by private message now. False, and nothing is
// recorded, when they turned the question off, were already asked about this task, or got a message less
// than DMEvery ago. Runs in a transaction locking advice_prefs before inserting advice_answers so a
// concurrent AskAdvice never consumes the DMEvery budget without sending a message.
func (s *Store) ClaimAdviceDM(ctx context.Context, principal, room string, now time.Time) (bool, error) {
	nowUTC := now.UTC()
	cutoff := nowUTC.Add(-DMEvery)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO advice_prefs (principal) VALUES ($1) ON CONFLICT DO NOTHING`, principal); err != nil {
			return err
		}
		var ask, due bool
		if err := tx.QueryRow(ctx, `SELECT ask, (dm_at IS NULL OR dm_at <= $2) FROM advice_prefs WHERE principal = $1 FOR UPDATE`, principal, cutoff).Scan(&ask, &due); err != nil {
			return err
		}
		if !ask || !due {
			return errDMNotClaimed
		}
		tag, err := tx.Exec(ctx, `INSERT INTO advice_answers (room_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`, room, principal)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errDMNotClaimed
		}
		_, err = tx.Exec(ctx, `UPDATE advice_prefs SET dm_at = $2 WHERE principal = $1`, principal, nowUTC)
		return err
	})
	if errors.Is(err, errDMNotClaimed) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: claim advice message: %w", err)
	}
	return true, nil
}

// AdviceAnswer is principal's own answer about room. False when they were never asked.
func (s *Store) AdviceAnswer(ctx context.Context, principal, room string) (a AdviceAnswer, asked bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT answer, entry FROM advice_answers WHERE room_id = $1 AND principal = $2`, room, principal).Scan(&a.Answer, &a.Entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdviceAnswer{}, false, nil
	}
	if err != nil {
		return AdviceAnswer{}, false, fmt.Errorf("store: advice answer: %w", err)
	}
	return a, true, nil
}

// AnswerAdvice records or changes principal's answer about room. It deletes an open tip brought by
// an earlier answer when it was never shown at start; when shown > 0 (history from an older room),
// it preserves the row and its shown count while clearing the revoked offer.
func (s *Store) AnswerAdvice(ctx context.Context, principal, room, answer string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO advice_answers (room_id, principal, answer) VALUES ($1, $2, $3)
			ON CONFLICT (room_id, principal) DO UPDATE SET answer = EXCLUDED.answer, entry = ''
			WHERE advice_answers.answer <> EXCLUDED.answer`, room, principal, answer); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM advice_tips WHERE principal = $1 AND room_id = $2 AND state = 'open' AND pain <> $3 AND shown = 0`, principal, room, answer); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE advice_tips SET room_id = '', fresh = false, kept = false, seen = true, updated_at = now()
			WHERE principal = $1 AND room_id = $2 AND state = 'open' AND pain <> $3 AND shown > 0`, principal, room, answer)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: answer advice: %w", err)
	}
	return nil
}

// OfferTip records t, and when it inserts or re-opens the tip for a new task, records on that task's
// answer that this is the tip it brought and returns changed = true. The same task again changes
// nothing; another task with the same pain brings the tip back unseen; a dismissed tip stays dismissed.
func (s *Store) OfferTip(ctx context.Context, t Tip) (changed bool, err error) {
	repository := strings.ToLower(t.Repository)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO advice_tips (principal, repository, entry, pain, room_id) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (principal, repository, entry) DO UPDATE SET
				pain = EXCLUDED.pain, room_id = EXCLUDED.room_id, state = 'open', fresh = true, seen = false, updated_at = now()
			WHERE advice_tips.state <> 'dismissed' AND advice_tips.room_id <> EXCLUDED.room_id`,
			t.Principal, repository, t.Entry, t.Pain, t.RoomID)
		if err != nil {
			return err
		}
		changed = tag.RowsAffected() == 1
		if !changed {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE advice_answers SET entry = $3, repository = CASE WHEN repository = '' THEN $4 ELSE repository END WHERE room_id = $1 AND principal = $2`,
			t.RoomID, t.Principal, t.Entry, repository)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: offer tip: %w", err)
	}
	return changed, nil
}

// Tips is every tip of principal, the last changed first.
func (s *Store) Tips(ctx context.Context, principal string) ([]Tip, error) {
	rows, err := s.pool.Query(ctx, `SELECT principal, repository, entry, pain, room_id, state, kept, fresh, seen, shown, updated_at
		FROM advice_tips WHERE principal = $1 ORDER BY updated_at DESC, repository, entry LIMIT 200`, principal)
	if err != nil {
		return nil, fmt.Errorf("store: tips: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t Tip, err error) {
		err = r.Scan(&t.Principal, &t.Repository, &t.Entry, &t.Pain, &t.RoomID, &t.State, &t.Kept, &t.Fresh, &t.Seen, &t.Shown, &t.UpdatedAt)
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: tips: %w", err)
	}
	return out, nil
}

// tipActs is what each act writes. "shown" clears kept too, so a kept tip is not shown at every start.
var tipActs = map[string]string{
	"shown":     `fresh = false, kept = false, shown = shown + 1`,
	"kept":      `kept = true, state = 'open'`,
	"used":      `state = 'used', kept = false, fresh = false, seen = true, shown = 0`,
	"dismissed": `state = 'dismissed', kept = false, fresh = false, seen = true, room_id = ''`,
}

// MarkTipsSeen clears the bell's unread dot for principal's open tips without changing updated_at,
// so opening the bell does not extend retention.
func (s *Store) MarkTipsSeen(ctx context.Context, principal string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE advice_tips SET seen = true WHERE principal = $1 AND state = 'open' AND NOT seen`, principal); err != nil {
		return fmt.Errorf("store: mark tips seen: %w", err)
	}
	return nil
}

// ActOnTip records what principal did with their own tip. False when they have no such tip.
func (s *Store) ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error) {
	set, ok := tipActs[act]
	if !ok {
		return false, errors.New("store: act on tip: not an act")
	}
	// set is one of the constants above, never input.
	tag, err := s.pool.Exec(ctx, `UPDATE advice_tips SET `+set+`, updated_at = now()
		WHERE principal = $1 AND repository = $2 AND entry = $3 AND state <> 'dismissed'`, principal, strings.ToLower(repository), entry)
	if err != nil {
		return false, fmt.Errorf("store: act on tip: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AdvicePrefs is principal's switches, both on until they turn one off.
func (s *Store) AdvicePrefs(ctx context.Context, principal string) (AdvicePrefs, error) {
	p := AdvicePrefs{Ask: true, Start: true}
	err := s.pool.QueryRow(ctx, `SELECT ask, at_start FROM advice_prefs WHERE principal = $1`, principal).Scan(&p.Ask, &p.Start)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return AdvicePrefs{}, fmt.Errorf("store: advice switches: %w", err)
	}
	return p, nil
}

// SetAdvicePrefs turns principal's switches on or off; a nil one stays as it is.
func (s *Store) SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error {
	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_prefs (principal, ask, at_start) VALUES ($1, COALESCE($2::boolean, true), COALESCE($3::boolean, true))
		ON CONFLICT (principal) DO UPDATE SET ask = COALESCE($2, advice_prefs.ask), at_start = COALESCE($3, advice_prefs.at_start)`, principal, ask, start); err != nil {
		return fmt.Errorf("store: set advice switches: %w", err)
	}
	return nil
}

// PurgeTips deletes the tips nobody changed for tipRetention. Retention's role runs it.
func (s *Store) PurgeTips(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM advice_tips WHERE updated_at < $1`, now.UTC().Add(-tipRetention))
	if err != nil {
		return 0, fmt.Errorf("store: purge tips: %w", err)
	}
	return tag.RowsAffected(), nil
}
