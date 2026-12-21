// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/capwire"
)

// Capability ledger sentinel errors; callers compare with errors.Is.
var (
	ErrNoCapability       = errors.New("no such capability grant")
	ErrCapabilityConflict = errors.New("capability conflict")
	ErrCapabilityState    = errors.New("capability grant state does not allow transition")
)

const (
	// MaxOpenCapabilities caps one OpenCapabilities page.
	MaxOpenCapabilities = 100
)

func newCapabilityGrantID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("store: generate capability grant id: %w", err)
	}
	return "cap" + hex.EncodeToString(buf[:]), nil
}

// EnrollCapability registers bindingID's immutable ScopeDigest tombstone. An identical digest
// succeeds idempotently; a different digest under an existing bindingID returns
// ErrCapabilityConflict.
func (s *Store) EnrollCapability(ctx context.Context, bindingID, scopeDigest string) error {
	if !capwire.ValidID(bindingID) || !capwire.ValidDigest(scopeDigest) {
		return fmt.Errorf("store: enroll capability: invalid id or digest")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: enroll capability %s: %w", bindingID, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existing string
	err = tx.QueryRow(ctx, `SELECT scope_digest FROM capability_versions WHERE binding_id = $1`, bindingID).Scan(&existing)
	switch {
	case err == nil:
		if existing != scopeDigest {
			return fmt.Errorf("store: capability %s already enrolled with another scope digest: %w", bindingID, ErrCapabilityConflict)
		}
		return nil
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("store: read capability version %s: %w", bindingID, err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO capability_versions (binding_id, scope_digest) VALUES ($1, $2)`, bindingID, scopeDigest); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			var cur string
			if qerr := s.pool.QueryRow(ctx, `SELECT scope_digest FROM capability_versions WHERE binding_id = $1`, bindingID).Scan(&cur); qerr == nil && cur == scopeDigest {
				return nil
			}
			return fmt.Errorf("store: capability %s enrolled concurrently with another digest: %w", bindingID, ErrCapabilityConflict)
		}
		return fmt.Errorf("store: insert capability version %s: %w", bindingID, err)
	}
	if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
		Action:      "enroll",
		ActorKind:   "system",
		ActorSub:    "factory",
		Decision:    "allowed",
		ScopeDigest: scopeDigest,
	}); err != nil {
		return fmt.Errorf("store: audit capability enrollment %s: %w", bindingID, err)
	}
	return tx.Commit(ctx)
}

// ProposeCapability persists a verified Grant proposal in PostgreSQL, creating an active grant
// when preauthorized or pending when review is required. An identical replay by (originIssuer,
// originSub, originKind, requestID) returns the existing receipt with Created == false; conflicting
// inputs or scope under the same requestID return ErrCapabilityConflict.
func (s *Store) ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	if p.RequestID == "" || p.OriginIssuer == "" || p.OriginSub == "" || p.OriginKind == "" ||
		!capwire.ValidID(p.BindingID) || !capwire.ValidDigest(p.Grant.ScopeDigest) || !capwire.ValidDigest(p.Grant.InputDigest) {
		return capwire.Receipt{}, errors.New("store: invalid capability proposal")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: propose capability: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Require matching enrolled scope digest (no clock gate against ReviewedAt so out-of-order
	// setup and fresh-DB recovery never lock out opted-in repositories).
	var enrolledDigest string
	err = tx.QueryRow(ctx, `SELECT scope_digest FROM capability_versions WHERE binding_id = $1`, p.BindingID).Scan(&enrolledDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, fmt.Errorf("store: capability %s not enrolled: %w", p.BindingID, ErrCapabilityConflict)
	}
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: check capability version %s: %w", p.BindingID, err)
	}
	if enrolledDigest != p.Grant.ScopeDigest {
		return capwire.Receipt{}, fmt.Errorf("store: capability %s scope digest mismatch: %w", p.BindingID, ErrCapabilityConflict)
	}

	// Check idempotent replay first.
	var existID, existState, existScopeDigest, existInputDigest, existBinding, existRoom, existTask string
	var existVer int
	err = tx.QueryRow(ctx, `SELECT grant_id, state, version, scope_digest, input_digest, binding_id, room_id, task_name
		FROM capability_grants
		WHERE requester_issuer = $1 AND requester_sub = $2 AND requester_kind = $3 AND request_id = $4`,
		p.OriginIssuer, p.OriginSub, p.OriginKind, p.RequestID).
		Scan(&existID, &existState, &existVer, &existScopeDigest, &existInputDigest, &existBinding, &existRoom, &existTask)
	if err == nil {
		if existBinding != p.BindingID || existScopeDigest != p.Grant.ScopeDigest || existInputDigest != p.Grant.InputDigest ||
			existRoom != p.Grant.Scope.Room || existTask != p.Grant.Scope.Task {
			return capwire.Receipt{}, fmt.Errorf("store: request %s already bound to another proposal: %w", p.RequestID, ErrCapabilityConflict)
		}
		return capwire.Receipt{ID: existID, State: existState, Version: existVer, Created: false}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, fmt.Errorf("store: lookup capability replay: %w", err)
	}

	state := capwire.GrantPending
	if p.Grant.Approval == capwire.ApprovalPreauthorized {
		state = capwire.GrantActive
	}
	id, err := newCapabilityGrantID()
	if err != nil {
		return capwire.Receipt{}, err
	}
	inputsJSON, err := json.Marshal(p.Grant.Inputs)
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: marshal capability inputs: %w", err)
	}
	if len(inputsJSON) == 0 || string(inputsJSON) == "null" {
		inputsJSON = []byte("{}")
	}
	reviewGroups := p.Grant.ReviewGroups
	if reviewGroups == nil {
		reviewGroups = []string{}
	}

	_, err = tx.Exec(ctx, `INSERT INTO capability_grants (
		grant_id, version, state, binding_id, repository, task_name, task_uid, room_id, room_uid,
		run_id, run_uid, environment, target, provider, operation, audience, output_schema,
		approval, review_groups, requester_issuer, requester_sub, requester_kind, request_id,
		scope_digest, input_digest, inputs_json, max_duration_ms, max_calls, max_concurrent,
		max_result_bytes, expires_at
	) VALUES (
		$1, 1, $2, $3, $4, $5, $6, $7, $8,
		$9, $10, $11, $12, $13, $14, $15, $16,
		$17, $18, $19, $20, $21, $22,
		$23, $24, $25, $26, $27, $28,
		$29, $30
	)`,
		id, state, p.BindingID, strings.ToLower(p.Grant.Scope.Repository), p.Grant.Scope.Task, p.Grant.Scope.TaskUID,
		p.Grant.Scope.Room, p.Grant.Scope.RoomUID, p.Grant.Scope.Run, p.Grant.Scope.RunUID,
		p.Grant.Scope.Environment, p.Grant.Scope.Target, p.Grant.Scope.Provider, p.Grant.Scope.Operation,
		p.Grant.Scope.Audience, p.Grant.Output, p.Grant.Approval, reviewGroups,
		p.OriginIssuer, p.OriginSub, p.OriginKind, p.RequestID,
		p.Grant.ScopeDigest, p.Grant.InputDigest, inputsJSON, p.Grant.MaxDuration.Milliseconds(),
		p.Grant.MaxCalls, p.Grant.MaxConcurrent, p.Grant.MaxResultBytes, p.Grant.ExpiresAt.UTC(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return capwire.Receipt{}, fmt.Errorf("store: concurrent proposal conflict: %w", ErrCapabilityConflict)
		}
		return capwire.Receipt{}, fmt.Errorf("store: insert capability grant: %w", err)
	}

	if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
		GrantID:     id,
		Action:      "propose",
		ActorIssuer: p.OriginIssuer,
		ActorSub:    p.OriginSub,
		ActorKind:   p.OriginKind,
		RequestID:   p.RequestID,
		Decision:    "allowed",
		ScopeDigest: p.Grant.ScopeDigest,
		InputDigest: p.Grant.InputDigest,
		Destination: p.Grant.Scope.Room,
	}); err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: audit capability proposal: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: commit capability proposal: %w", err)
	}
	return capwire.Receipt{ID: id, State: state, Version: 1, Created: true}, nil
}

// Capability loads one capability grant and all of its operations by opaque grant ID.
func (s *Store) Capability(ctx context.Context, id string) (capwire.Record, error) {
	rec, err := scanCapabilityGrant(s.pool.QueryRow(ctx, capabilityGrantSelect+` WHERE grant_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Record{}, ErrNoCapability
	}
	if err != nil {
		return capwire.Record{}, fmt.Errorf("store: read capability %s: %w", id, err)
	}
	ops, err := s.capabilityOperations(ctx, id)
	if err != nil {
		return capwire.Record{}, err
	}
	rec.Operations = ops
	return rec, nil
}

// OpenCapabilities pages non-settled grants (pending, active, or any grant with a reserved/unknown
// operation) in stable grant_id order for recovery, cancellation sweeps, and Needs you aggregation.
func (s *Store) OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error) {
	if limit <= 0 || limit > MaxOpenCapabilities {
		limit = MaxOpenCapabilities
	}
	rows, err := s.pool.Query(ctx, capabilityGrantSelect+`
		WHERE grant_id > $1
		  AND (
		    state IN ('pending', 'active')
		    OR EXISTS (
		      SELECT 1 FROM capability_operations op
		      WHERE op.grant_id = capability_grants.grant_id
		        AND op.state IN ('reserved', 'unknown')
		    )
		  )
		ORDER BY grant_id ASC
		LIMIT $2`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list open capabilities: %w", err)
	}
	defer rows.Close()
	return s.collectCapabilityRecords(ctx, rows)
}

// CapabilitiesByRoom lists grants for a single room (newest first, up to limit) so the room UI
// can render active status, call counts, and pending approvals.
func (s *Store) CapabilitiesByRoom(ctx context.Context, roomID string, limit int) ([]capwire.Record, error) {
	if limit <= 0 || limit > MaxOpenCapabilities {
		limit = MaxOpenCapabilities
	}
	rows, err := s.pool.Query(ctx, capabilityGrantSelect+`
		WHERE room_id = $1
		ORDER BY created_at DESC, grant_id DESC
		LIMIT $2`, roomID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list room capabilities: %w", err)
	}
	defer rows.Close()
	return s.collectCapabilityRecords(ctx, rows)
}

func (s *Store) collectCapabilityRecords(ctx context.Context, rows pgx.Rows) ([]capwire.Record, error) {
	var out []capwire.Record
	for rows.Next() {
		rec, err := scanCapabilityGrant(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan capability grant: %w", err)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		ops, err := s.capabilityOperations(ctx, out[i].Receipt.ID)
		if err != nil {
			return nil, err
		}
		out[i].Operations = ops
	}
	return out, nil
}

func (s *Store) capabilityOperations(ctx context.Context, grantID string) ([]capwire.OperationRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT operation_id, attempt_id, provider_id, state, reason,
		correlation_id, schema_id, finding_digest, released, released_seq, created_at, updated_at
		FROM capability_operations
		WHERE grant_id = $1
		ORDER BY created_at ASC, operation_id ASC`, grantID)
	if err != nil {
		return nil, fmt.Errorf("store: list operations for grant %s: %w", grantID, err)
	}
	defer rows.Close()
	var ops []capwire.OperationRecord
	for rows.Next() {
		var op capwire.OperationRecord
		if err := rows.Scan(&op.OperationID, &op.AttemptID, &op.ProviderID, &op.State, &op.Reason,
			&op.CorrelationID, &op.Schema, &op.FindingDigest, &op.Released, &op.ReleasedSeq,
			&op.CreatedAt, &op.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan operation: %w", err)
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

const capabilityGrantSelect = `SELECT
	grant_id, version, state, binding_id, repository, task_name, task_uid, room_id, room_uid,
	run_id, run_uid, environment, target, provider, operation, audience, output_schema,
	approval, review_groups, requester_issuer, requester_sub, requester_kind,
	reviewer_issuer, reviewer_sub, scope_digest, input_digest, inputs_json,
	max_duration_ms, max_calls, calls_spent, max_concurrent, max_result_bytes,
	expires_at, created_at, updated_at
FROM capability_grants`

func scanCapabilityGrant(r pgx.Row) (capwire.Record, error) {
	var rec capwire.Record
	var reviewerIssuer, reviewerSub string
	var inputsRaw []byte
	var maxDurationMS int64
	err := r.Scan(
		&rec.Receipt.ID, &rec.Receipt.Version, &rec.Receipt.State,
		&rec.Grant.Scope.BindingID, &rec.Grant.Scope.Repository,
		&rec.Grant.Scope.Task, &rec.Grant.Scope.TaskUID,
		&rec.Grant.Scope.Room, &rec.Grant.Scope.RoomUID,
		&rec.Grant.Scope.Run, &rec.Grant.Scope.RunUID,
		&rec.Grant.Scope.Environment, &rec.Grant.Scope.Target,
		&rec.Grant.Scope.Provider, &rec.Grant.Scope.Operation,
		&rec.Grant.Scope.Audience, &rec.Grant.Output,
		&rec.Grant.Approval, &rec.Grant.ReviewGroups,
		&rec.Grant.Requester.Issuer, &rec.Grant.Requester.Sub, &rec.Grant.Requester.Kind,
		&reviewerIssuer, &reviewerSub,
		&rec.Grant.ScopeDigest, &rec.Grant.InputDigest, &inputsRaw,
		&maxDurationMS, &rec.Grant.MaxCalls, &rec.CallsSpent, &rec.Grant.MaxConcurrent, &rec.Grant.MaxResultBytes,
		&rec.Grant.ExpiresAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return capwire.Record{}, err
	}
	rec.Grant.MaxDuration = time.Duration(maxDurationMS) * time.Millisecond
	if len(inputsRaw) > 0 {
		_ = json.Unmarshal(inputsRaw, &rec.Grant.Inputs)
	}
	if reviewerIssuer != "" || reviewerSub != "" {
		rec.Reviewer = &capwire.Subject{Issuer: reviewerIssuer, Sub: reviewerSub, Kind: "human"}
	}
	return rec, nil
}

func insertCapabilityAuditTx(ctx context.Context, tx pgx.Tx, ev capwire.AuditEvent) error {
	var auditID int64
	err := tx.QueryRow(ctx, `INSERT INTO capability_audit (
		grant_id, operation_id, action, actor_issuer, actor_sub, actor_kind,
		request_id, confirmation_digest, decision, reason,
		scope_digest, input_digest, correlation_id, outcome_state, finding_digest, destination
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
	RETURNING event_id`,
		ev.GrantID, ev.OperationID, ev.Action, ev.ActorIssuer, ev.ActorSub, ev.ActorKind,
		ev.RequestID, ev.ConfirmationDigest, ev.Decision, ev.Reason,
		ev.ScopeDigest, ev.InputDigest, ev.CorrelationID, ev.OutcomeState, ev.FindingDigest, ev.Destination,
	).Scan(&auditID)
	if err != nil {
		return err
	}
	priority := int16(1)
	switch ev.Action {
	case "release", "revoke", "complete", "reconcile", "deny", "expire":
		priority = 2
	}
	payload, merr := json.Marshal(ev)
	if merr != nil {
		return merr
	}
	return EnqueueCapabilityAuditOutboxTx(ctx, tx, auditID, priority, payload)
}
