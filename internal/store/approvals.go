// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/envelope"
)

var (
	// ErrAlreadyDecided is a decision on an approval that is no longer pending:
	// the first valid decision won, or its call already has a result, or its run ended.
	ErrAlreadyDecided = errors.New("already_decided")
	// ErrApprovalExpired is a human decision on an approval past its deadline:
	// the deadline decides, so a late decision never wins over the expiry sweep.
	ErrApprovalExpired = errors.New("approval_expired")
	// ErrNoApproval is an approval id the room log does not hold.
	ErrNoApproval = errors.New("no such approval")
	// ErrBadDecision is a human decision other than approved or denied.
	ErrBadDecision = errors.New("a decision is approved or denied")
	// ErrTooLarge is an approval whose request event would exceed the payload cap:
	// stored as an oversize stub, it would not be the request the row records.
	ErrTooLarge = errors.New("the approval request exceeds the payload cap")
	// ErrBindingConflict is a retried output approval naming another digest or branch than the one
	// its output's approval already binds.
	ErrBindingConflict = errors.New("the output's approval binds another digest or branch")
)

// An approval's states: pending, then closed once (SP2 §6).
const (
	ApprovalPending    = "pending"
	ApprovalApproved   = "approved"
	ApprovalDenied     = "denied"
	ApprovalExpired    = "expired"
	ApprovalSuperseded = "superseded"
)

// The reasons the broker closes an approval with.
const (
	reasonExpired    = "no decision before the deadline"
	reasonSuperseded = "the call already has a result"
	reasonRunEnded   = "the run ended"
	// reasonPushSuperseded closes a waiting push's approval that a later push of its run replaced.
	reasonPushSuperseded = "a later push of the run replaced it"
)

// Approval is one row of the approvals projection.
type Approval struct {
	ID, RoomID, RunID, EventID, CallID, Class, State string
	// BindingBranch is the branch a forge.push approval binds, from the run's AgentRun (D5): the
	// boundary the repository ruleset already enforces on that run's token. Empty otherwise.
	BindingBranch string
	// BindingDigest and BindingOutput bind a factory-requested forge.push approval to one push
	// bundle's digest and the output id that carries it (hardening HR28). Empty on every other row.
	BindingDigest, BindingOutput string
	Action                       json.RawMessage
	Prompters                    []string
	RequestedSeq                 int64
	RequestedAt, ExpiresAt       time.Time
	// DecidedBy is who closed the row, a human or the broker; empty while pending.
	DecidedBy string
}

// DigestBound reports whether a is a factory-requested approval of one push bundle (HR28).
func (a Approval) DigestBound() bool { return a.BindingDigest != "" }

const approvalCols = `approval_id, room_id, run_id, event_id, call_id, class, state, action, prompters, requested_seq,
	requested_at, expires_at, binding_branch, binding_digest, binding_output, coalesce(decided_by, '')`

func scanApproval(row pgx.Row) (Approval, error) {
	var a Approval
	var action []byte
	err := row.Scan(&a.ID, &a.RoomID, &a.RunID, &a.EventID, &a.CallID, &a.Class, &a.State, &action, &a.Prompters,
		&a.RequestedSeq, &a.RequestedAt, &a.ExpiresAt, &a.BindingBranch, &a.BindingDigest, &a.BindingOutput, &a.DecidedBy)
	a.Action = action
	return a, err
}

// answeredSQL is an approval a's call with a tool_result after its request: the
// harness ran or rejected it, so nobody decides it any more (5.2 contract 5).
// After the request only: a reused call id's earlier result answers nothing.
// It reads through events_tool_results (indexed on md5(payload->>'callId') so
// multi-kilobyte provider call ids stay under PostgreSQL's B-tree limit) and
// rechecks exact equality on payload->>'callId'. Every use is guarded by
// bridgeBoundSQL.
const answeredSQL = `EXISTS (SELECT 1 FROM events e WHERE e.room_id = a.room_id AND e.run_id = a.run_id
	AND e.type = 'tool_result' AND md5(e.payload->>'callId') = md5(a.call_id)
	AND e.payload->>'callId' = a.call_id AND e.seq > a.requested_seq)`

// bridgeBoundSQL is an approval a that a bridge call asked for, which answeredSQL and endedSQL may
// close. A digest-bound row has no bridge call behind it and outlives its run (HR28): the factory
// applies the push it holds, and it closes by decision, expiry or the factory's supersede.
const bridgeBoundSQL = `a.binding_digest = ''`

// endedSQL is an approval a whose run has left the room: the broker's own
// participant{left} (runwatch.Events), appended once the run is terminal. Nothing
// will apply a decision, so nobody is asked any more. Before or after the request
// alike: a request that raced the run's end is just as dead. It reads through
// events_broker_scopes. Every use is guarded by bridgeBoundSQL.
const endedSQL = `EXISTS (SELECT 1 FROM events e WHERE e.room_id = a.room_id AND e.origin = 'broker'
	AND e.origin_client = 'broker:run:' || a.run_id AND e.type = 'participant' AND e.payload->>'change' = 'left')`

// RequestApproval records a pending approval and appends approval_requested in
// one transaction, fenced on the run's bridge lease like its other appends
// (Ruling Y). It is idempotent per (room, run, eventId): a bridge that re-sends
// the request, after a restart too, gets the stored approval back and no event.
func (s *Store) RequestApproval(ctx context.Context, a Approval, d envelope.Draft) (Approval, envelope.Event, error) {
	got, ev, err := s.requestApproval(ctx, a, d)
	if err != nil {
		return Approval{}, envelope.Event{}, fmt.Errorf("store: request approval in room %s: %w", a.RoomID, err)
	}
	return got, ev, nil
}

func (s *Store) requestApproval(ctx context.Context, a Approval, d envelope.Draft) (Approval, envelope.Event, error) {
	if a.ID == "" || a.EventID == "" || a.CallID == "" || a.Class == "" || !envelope.ValidID(a.RunID) {
		return Approval{}, envelope.Event{}, errors.New("an approval names its id, run, event, call and class")
	}
	if a.Prompters == nil {
		a.Prompters = []string{}
	}
	a.ExpiresAt = a.ExpiresAt.UTC().Truncate(time.Microsecond)
	d.RoomID, d.RunID, d.Type = a.RoomID, a.RunID, envelope.ApprovalRequested
	d.Payload = envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: a.ID, CallID: a.CallID, Class: a.Class,
		Branch: a.BindingBranch, Action: a.Action, ExpiresAt: a.ExpiresAt, Prompters: a.Prompters})
	if err := d.Validate(); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	if len(d.Payload) > envelope.MaxPayload {
		return Approval{}, envelope.Event{}, ErrTooLarge
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Approval{}, envelope.Event{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The room's row lock serialises a request and its retry: the second finds the first's row.
	if _, _, err := lockRoom(ctx, tx, a.RoomID); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	existing, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals
		WHERE room_id = $1 AND run_id = $2 AND event_id = $3`, a.RoomID, a.RunID, a.EventID))
	if err == nil {
		return existing, envelope.Event{}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, envelope.Event{}, err
	}
	ev, dup, err := s.appendTx(ctx, tx, d, fence{bridgeRun: a.RunID}, false)
	if err != nil {
		return Approval{}, envelope.Event{}, err
	}
	if dup { // the key holds another event: this request was never recorded
		return Approval{}, envelope.Event{}, ErrKeyConflict
	}
	if err := tx.QueryRow(ctx, `INSERT INTO approvals (approval_id, room_id, run_id, event_id, call_id, class, action,
		binding_branch, prompters, state, requested_seq, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',$10,$11) RETURNING requested_at`,
		a.ID, a.RoomID, a.RunID, a.EventID, a.CallID, a.Class, []byte(a.Action), a.BindingBranch, a.Prompters, ev.Seq,
		a.ExpiresAt,
	).Scan(&a.RequestedAt); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	a.State, a.RequestedSeq = ApprovalPending, ev.Seq
	return a, ev, tx.Commit(ctx)
}

var (
	outputApprovalDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
	outputApprovalOutput = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// RequestOutputApproval records a pending forge.push approval bound to one push bundle (hardening
// HR27, HR28) and appends its approval_requested, in one transaction. The factory asks for it, so
// no bridge lease fences it: a's run may have ended. a names its id, room, run, branch, digest,
// output, action, prompters and deadline; its event and call ids are "output:<output>". It is
// idempotent per (run, output): a retried request gets the stored approval back and no event.
func (s *Store) RequestOutputApproval(ctx context.Context, a Approval, d envelope.Draft) (Approval, envelope.Event, error) {
	switch {
	case a.Class != "forge.push" || a.BindingBranch == "" || !outputApprovalDigest.MatchString(a.BindingDigest) ||
		!outputApprovalOutput.MatchString(a.BindingOutput):
		return Approval{}, envelope.Event{}, errors.New("store: an output approval is a forge.push of a branch, a digest and an output")
	case !isJSONObject(a.Action):
		return Approval{}, envelope.Event{}, errors.New("store: an output approval's action is a JSON object")
	}
	a.EventID, a.CallID = "output:"+a.BindingOutput, "output:"+a.BindingOutput
	got, ev, err := s.requestOutputApproval(ctx, a, d)
	if err != nil {
		return Approval{}, envelope.Event{}, fmt.Errorf("store: request output approval in room %s: %w", a.RoomID, err)
	}
	return got, ev, nil
}

func (s *Store) requestOutputApproval(ctx context.Context, a Approval, d envelope.Draft) (Approval, envelope.Event, error) {
	if a.ID == "" || !envelope.ValidID(a.RunID) {
		return Approval{}, envelope.Event{}, errors.New("an approval names its id and run")
	}
	if a.Prompters == nil {
		a.Prompters = []string{}
	}
	a.ExpiresAt = a.ExpiresAt.UTC().Truncate(time.Microsecond)
	d.RoomID, d.RunID, d.Type = a.RoomID, a.RunID, envelope.ApprovalRequested
	d.Payload = envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: a.ID, CallID: a.CallID, Class: a.Class,
		Branch: a.BindingBranch, Digest: a.BindingDigest, Output: a.BindingOutput, Action: a.Action,
		ExpiresAt: a.ExpiresAt, Prompters: a.Prompters})
	if err := d.Validate(); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	if len(d.Payload) > envelope.MaxPayload {
		return Approval{}, envelope.Event{}, ErrTooLarge
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Approval{}, envelope.Event{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The room's row lock serialises a request and its retry: the second finds the first's row.
	if _, _, err := lockRoom(ctx, tx, a.RoomID); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	existing, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals
		WHERE room_id = $1 AND run_id = $2 AND binding_output = $3`, a.RoomID, a.RunID, a.BindingOutput))
	if err == nil {
		// A retry names the same binding; another digest or branch for the output is a conflict,
		// never an answer with the row the first request recorded.
		if existing.BindingDigest != a.BindingDigest || existing.BindingBranch != a.BindingBranch {
			return Approval{}, envelope.Event{}, ErrBindingConflict
		}
		return existing, envelope.Event{}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, envelope.Event{}, err
	}
	ev, dup, err := s.appendTx(ctx, tx, d, fence{}, false)
	if err != nil {
		return Approval{}, envelope.Event{}, err
	}
	if dup { // the key holds another event: this request was never recorded
		return Approval{}, envelope.Event{}, ErrKeyConflict
	}
	if err := tx.QueryRow(ctx, `INSERT INTO approvals (approval_id, room_id, run_id, event_id, call_id, class, action,
		binding_branch, binding_digest, binding_output, prompters, state, requested_seq, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'pending',$12,$13) RETURNING requested_at`,
		a.ID, a.RoomID, a.RunID, a.EventID, a.CallID, a.Class, []byte(a.Action), a.BindingBranch, a.BindingDigest,
		a.BindingOutput, a.Prompters, ev.Seq, a.ExpiresAt,
	).Scan(&a.RequestedAt); err != nil {
		return Approval{}, envelope.Event{}, err
	}
	a.State, a.RequestedSeq = ApprovalPending, ev.Seq
	return a, ev, tx.Commit(ctx)
}

// CloseOutputApproval closes a pending digest-bound approval as state, which is superseded only:
// the factory's close when a later push of the run replaces the one it held (HR27). A row already
// closed is returned as it is, with no event. A row that is not digest-bound is ErrNoApproval:
// the bridge's approvals are not the factory's to close.
func (s *Store) CloseOutputApproval(ctx context.Context, id, state string) (Approval, error) {
	if state != ApprovalSuperseded {
		return Approval{}, fmt.Errorf("store: close output approval %s: %w", id, ErrBadDecision)
	}
	a, err := s.Approval(ctx, id)
	switch {
	case err != nil:
		return Approval{}, err
	case !a.DigestBound():
		return Approval{}, fmt.Errorf("store: close output approval %s: %w", id, ErrNoApproval)
	case a.State != ApprovalPending:
		return a, nil
	}
	_, closed, _, err := s.closeApproval(ctx, id, state, brokerActor, reasonPushSuperseded, brokerClose(id))
	switch {
	case errors.Is(err, ErrAlreadyDecided): // decided since the read
		return s.Approval(ctx, id)
	case err != nil:
		return Approval{}, fmt.Errorf("store: close output approval %s: %w", id, err)
	}
	return closed, nil
}

// isJSONObject reports whether raw is a JSON object.
func isJSONObject(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal(raw, &obj) == nil && obj != nil
}

// Decide records a human's decision, approved or denied, and appends
// approval_decided in one transaction. UPDATE … WHERE state = 'pending' under the
// room's row lock is the whole race (§2): the first valid decision wins, and every
// later one, a supersede included, is ErrAlreadyDecided. A decision on a call that
// already has a result closes the approval as superseded and is ErrAlreadyDecided
// too. One past the deadline, read in the same transaction, closes it as expired
// and is ErrApprovalExpired, as is any decision on an expired approval. Like the driver's acts, d's key is checked first: a
// replayed decision returns its stored event, and a key stored for anything else
// is ErrKeyConflict.
func (s *Store) Decide(ctx context.Context, approvalID, decision, by, reason string, d envelope.Draft) (envelope.Event, Approval, error) {
	if decision != ApprovalApproved && decision != ApprovalDenied {
		return envelope.Event{}, Approval{}, fmt.Errorf("store: decide approval %s: %w", approvalID, ErrBadDecision)
	}
	// A replayed decision answers with its stored event: dup is not an error here.
	ev, a, _, err := s.closeApproval(ctx, approvalID, decision, by, reason, d)
	if err != nil {
		return envelope.Event{}, a, fmt.Errorf("store: decide approval %s: %w", approvalID, err)
	}
	return ev, a, nil
}

// brokerClose is the draft of the broker's own close of an approval: one key per
// approval, so two leaders' sweeps write it once.
func brokerClose(approvalID string) envelope.Draft {
	return envelope.Draft{Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: brokerActor}, Origin: envelope.OriginBroker,
		OriginClient: "broker:approval:" + approvalID, OriginSeq: 1}
}

// brokerActor closes approvals that expired or were superseded.
const brokerActor = "system:room-broker"

// closeApproval closes approval id as state. Its bool reports a replay of d's key:
// the event is the one the first close stored, not a new one.
func (s *Store) closeApproval(ctx context.Context, id, state, by, reason string, d envelope.Draft) (envelope.Event, Approval, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return envelope.Event{}, Approval{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var roomID string
	if err := tx.QueryRow(ctx, `SELECT room_id FROM approvals WHERE approval_id = $1`, id).Scan(&roomID); errors.Is(err, pgx.ErrNoRows) {
		return envelope.Event{}, Approval{}, false, ErrNoApproval
	} else if err != nil {
		return envelope.Event{}, Approval{}, false, err
	}
	sealed, _, err := lockRoom(ctx, tx, roomID)
	if err != nil {
		return envelope.Event{}, Approval{}, false, err
	}
	d.RoomID = roomID
	// Before the seal and the state: the retry of a decision that won sees it won.
	if prev, dup, err := stored(ctx, tx, d); err != nil {
		return envelope.Event{}, Approval{}, false, err
	} else if dup {
		ev, a, err := replayedDecision(ctx, tx, prev, id)
		return ev, a, true, err
	}
	if sealed { // its approvals stay as they are (approvals_are_their_events)
		return envelope.Event{}, Approval{}, false, ErrSealed
	}
	human := state == ApprovalApproved || state == ApprovalDenied
	if human {
		// The deadline is read under the room's row lock that every close takes, on
		// the database's clock: a decision past it is refused here, whether or not
		// the sweep has run, so the sweep is cleanup and never the fence.
		var st string
		var answered, ended, late bool
		if err := tx.QueryRow(ctx, `SELECT a.state, `+bridgeBoundSQL+` AND `+answeredSQL+`, `+bridgeBoundSQL+` AND `+endedSQL+`,
			a.expires_at <= now() FROM approvals a
			WHERE a.approval_id = $1`, id).Scan(&st, &answered, &ended, &late); err != nil {
			return envelope.Event{}, Approval{}, false, err
		}
		var closeAs, why string
		refusal := ErrAlreadyDecided
		switch {
		case st == ApprovalExpired:
			return envelope.Event{}, Approval{}, false, ErrApprovalExpired
		case st != ApprovalPending:
			return envelope.Event{}, Approval{}, false, ErrAlreadyDecided
		case answered: // superseded before expired, as the sweep orders them
			closeAs, why = ApprovalSuperseded, reasonSuperseded
		case ended:
			closeAs, why = ApprovalSuperseded, reasonRunEnded
		case late:
			closeAs, why, refusal = ApprovalExpired, reasonExpired, ErrApprovalExpired
		}
		if closeAs != "" { // too late for anyone: close it for what it is, then refuse
			if _, _, err := s.closeTx(ctx, tx, id, closeAs, brokerActor, why, brokerClose(id)); err != nil {
				return envelope.Event{}, Approval{}, false, err
			}
			if err := tx.Commit(ctx); err != nil {
				return envelope.Event{}, Approval{}, false, err
			}
			return envelope.Event{}, Approval{}, false, refusal
		}
	}
	ev, a, err := s.closeTx(ctx, tx, id, state, by, reason, d)
	if err != nil {
		return envelope.Event{}, a, false, err
	}
	return ev, a, false, tx.Commit(ctx)
}

// closeTx moves a pending approval to state and appends its approval_decided,
// inside the caller's transaction and under the room's row lock.
func (s *Store) closeTx(ctx context.Context, tx pgx.Tx, id, state, by, reason string, d envelope.Draft) (envelope.Event, Approval, error) {
	a, err := scanApproval(tx.QueryRow(ctx, `UPDATE approvals SET state = $2, decided_by = $3, decided_at = now(),
		reason = nullif($4, '') WHERE approval_id = $1 AND state = 'pending' RETURNING `+approvalCols, id, state, by, reason))
	if errors.Is(err, pgx.ErrNoRows) {
		return envelope.Event{}, Approval{}, ErrAlreadyDecided
	}
	if err != nil {
		return envelope.Event{}, Approval{}, err
	}
	d.RoomID, d.RunID, d.Type = a.RoomID, a.RunID, envelope.ApprovalDecided
	p := envelope.ApprovalDecidedPayload{ApprovalID: id, Decision: state, Reason: reason}
	// A chat decision's draft carries its proof word in an ApprovalDecidedPayload; nothing else of
	// the caller's payload is the event's.
	var via envelope.ApprovalDecidedPayload
	if len(d.Payload) > 0 && json.Unmarshal(d.Payload, &via) == nil &&
		(via.Proof == envelope.ProofSigned || via.Proof == envelope.ProofUnsigned) {
		p.Proof = via.Proof
	}
	d.Payload = envelope.Must(p)
	ev, dup, err := s.appendTx(ctx, tx, d, fence{}, false)
	if err == nil && dup {
		err = ErrKeyConflict
	}
	if err != nil {
		return envelope.Event{}, a, err
	}
	return ev, a, nil
}

// replayedDecision answers a replayed key: the decision it stored on this
// approval, or ErrKeyConflict for a key used by anything else.
func replayedDecision(ctx context.Context, tx pgx.Tx, prev envelope.Event, id string) (envelope.Event, Approval, error) {
	var p envelope.ApprovalDecidedPayload
	if prev.Type != envelope.ApprovalDecided || json.Unmarshal(prev.Payload, &p) != nil || p.ApprovalID != id {
		return envelope.Event{}, Approval{}, ErrKeyConflict
	}
	a, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals WHERE approval_id = $1`, id))
	return prev, a, err
}

// ExpireDue closes every pending approval past its deadline as expired (§6
// Timeouts), in open rooms: a sealed room takes no event. It returns the events
// it appended; one a human decided meanwhile is skipped.
func (s *Store) ExpireDue(ctx context.Context) ([]envelope.Event, error) {
	return s.closeAll(ctx, `SELECT a.approval_id FROM approvals a JOIN rooms r USING (room_id)
		WHERE a.state = 'pending' AND NOT r.sealed AND a.expires_at < now() ORDER BY a.expires_at`,
		ApprovalExpired, reasonExpired)
}

// SupersedeAnswered closes as superseded every pending approval whose call has a
// tool_result (5.2 contract 5: the harness ran or rejected it), then every one
// whose run has ended: neither is left for approvers, nor counted as pending, nor
// holds its room AwaitingHuman.
func (s *Store) SupersedeAnswered(ctx context.Context) ([]envelope.Event, error) {
	answered, err := s.closeAll(ctx, `SELECT a.approval_id FROM approvals a JOIN rooms r USING (room_id)
		WHERE a.state = 'pending' AND NOT r.sealed AND `+bridgeBoundSQL+` AND `+answeredSQL+` ORDER BY a.requested_at`,
		ApprovalSuperseded, reasonSuperseded)
	if err != nil {
		return answered, err
	}
	ended, err := s.closeAll(ctx, `SELECT a.approval_id FROM approvals a JOIN rooms r USING (room_id)
		WHERE a.state = 'pending' AND NOT r.sealed AND `+bridgeBoundSQL+` AND `+endedSQL+` ORDER BY a.requested_at`,
		ApprovalSuperseded, reasonRunEnded)
	return append(answered, ended...), err
}

func (s *Store) closeAll(ctx context.Context, query, state, reason string) ([]envelope.Event, error) {
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("store: approvals to close %s: %w", state, err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("store: approvals to close %s: %w", state, err)
	}
	var out []envelope.Event
	for _, id := range ids {
		ev, _, dup, err := s.closeApproval(ctx, id, state, brokerActor, reason, brokerClose(id))
		switch {
		case errors.Is(err, ErrAlreadyDecided), errors.Is(err, ErrSealed):
			continue // decided or sealed since the read
		case err == nil && dup:
			continue // another sweep closed it since the read: its event is not ours to report
		case err != nil:
			return out, fmt.Errorf("store: close approval %s %s: %w", id, state, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

// Approval reads one approval, or ErrNoApproval.
func (s *Store) Approval(ctx context.Context, id string) (Approval, error) {
	a, err := scanApproval(s.pool.QueryRow(ctx, `SELECT `+approvalCols+` FROM approvals WHERE approval_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, fmt.Errorf("store: approval %s: %w", id, ErrNoApproval)
	}
	if err != nil {
		return Approval{}, fmt.Errorf("store: approval %s: %w", id, err)
	}
	return a, nil
}

// OpenApprovals lists the room's pending approvals, oldest first, for the state
// frame: a page's tail of 500 events may not reach back to a request.
func (s *Store) OpenApprovals(ctx context.Context, roomID string) ([]Approval, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+approvalCols+` FROM approvals WHERE room_id = $1 AND state = 'pending'
		ORDER BY requested_seq`, roomID)
	if err != nil {
		return nil, fmt.Errorf("store: open approvals of room %s: %w", roomID, err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Approval, error) { return scanApproval(r) })
	if err != nil {
		return nil, fmt.Errorf("store: open approvals of room %s: %w", roomID, err)
	}
	return out, nil
}

// OldestPending is the age of the oldest pending approval in an open room, and
// how many there are, on the database's clock.
func (s *Store) OldestPending(ctx context.Context) (time.Duration, int, error) {
	var secs float64
	var n int
	err := s.pool.QueryRow(ctx, `SELECT coalesce(extract(epoch FROM now() - min(a.requested_at)), 0)::float8, count(*)
		FROM approvals a JOIN rooms r USING (room_id) WHERE a.state = 'pending' AND NOT r.sealed`).Scan(&secs, &n)
	if err != nil {
		return 0, 0, fmt.Errorf("store: oldest pending approval: %w", err)
	}
	return time.Duration(secs * float64(time.Second)), n, nil
}

// prompterAmendersSQL is Prompters' amendment branch: the human authors of the room's
// task_amended messages, read through events_amendments (TestBriefReadsUseTheirIndex pins it).
const prompterAmendersSQL = `SELECT actor_id FROM events WHERE room_id = $1 AND type = 'message' AND actor_kind = 'human'
			AND payload->>'kind' = 'task_amended'`

// Prompters are the humans who prompted a run, whom OD-16's four-eyes rule keeps
// from deciding its approvals: whoever requested it, steered it, wrote a queued
// message its brief consumed or that was promoted to it, or amended the room's
// task (SI17). An amendment has no seq filter: every later brief quotes it, and
// Prompters is read when an approval is requested and snapshotted on its row, so
// an approval requested before the amendment keeps the prompters it had. The
// amendment branch's predicate is events_amendments' own.
func (s *Store) Prompters(ctx context.Context, roomID, runID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT actor_id FROM events WHERE room_id = $1 AND type = 'message'
			AND actor_kind = 'human' AND payload->>'delivery' = 'steering' AND payload->'to' ? ('agent:' || $2)
		UNION SELECT actor_id FROM events WHERE room_id = $1 AND type = 'state_changed' AND actor_kind = 'human'
			AND payload->>'kind' = 'run_requested' AND payload->>'runId' = $2
		UNION SELECT author FROM queue WHERE room_id = $1 AND run_id = $2
		UNION `+prompterAmendersSQL+`
		ORDER BY 1`, roomID, runID)
	if err != nil {
		return nil, fmt.Errorf("store: prompters of run %s: %w", runID, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("store: prompters of run %s: %w", runID, err)
	}
	return out, nil
}
