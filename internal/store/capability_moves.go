// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/capwire"
)

// MoveCapability applies one serialized state transition on a capability grant or operation.
// Release is handled exclusively by ReleaseCapability so every published finding is schema-checked
// and appended to the room log in the same transaction.
func (s *Store) MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error) {
	if m.GrantID == "" || m.Action == "" || m.ActorKind == "" {
		return capwire.Receipt{}, errors.New("store: capability move requires grantID, action, and actorKind")
	}
	if m.Action == capwire.MoveRelease {
		return capwire.Receipt{}, errors.New("store: use ReleaseCapability for release transitions")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: begin capability move: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Consume human confirmation requestID at most once across ALL grants.
	if m.ActorKind == "human" && m.RequestID != "" && (m.Action == capwire.MoveApprove || m.Action == capwire.MoveDeny) {
		var prevGrant, prevDigest, prevAction string
		err := tx.QueryRow(ctx, `SELECT grant_id, confirmation_digest, action FROM capability_audit
			WHERE actor_issuer = $1 AND actor_sub = $2 AND request_id = $3 AND actor_kind = 'human'`,
			m.ActorIssuer, m.ActorSub, m.RequestID).Scan(&prevGrant, &prevDigest, &prevAction)
		if err == nil {
			if prevGrant != m.GrantID || prevAction != m.Action || prevDigest != m.ConfirmationDigest {
				return capwire.Receipt{}, fmt.Errorf("store: confirmation %s already consumed for another action: %w", m.RequestID, ErrCapabilityConflict)
			}
			rec, rerr := loadGrantReceiptTx(ctx, tx, m.GrantID)
			if rerr != nil {
				return capwire.Receipt{}, rerr
			}
			rec.Created = false
			return rec, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return capwire.Receipt{}, err
		}
	}

	// For reserve, acquire transaction-scoped target advisory lock BEFORE locking the grant row so
	// concurrent grants competing for the same target's concurrency slot serialize cleanly without deadlock.
	if m.Action == capwire.MoveReserve {
		var target string
		if err := tx.QueryRow(ctx, `SELECT target FROM capability_grants WHERE grant_id = $1`, m.GrantID).Scan(&target); errors.Is(err, pgx.ErrNoRows) {
			return capwire.Receipt{}, ErrNoCapability
		} else if err != nil {
			return capwire.Receipt{}, err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('cap-target:' || $1))`, target); err != nil {
			return capwire.Receipt{}, err
		}
	}

	// Lock the grant row.
	var (
		version, maxCalls, callsSpent, maxConcurrent int
		state, bindingID, taskName, target, provider string
		scopeDigest, inputDigest, outputSchema       string
		expiresAt                                    time.Time
	)
	err = tx.QueryRow(ctx, `SELECT version, state, binding_id, task_name, target, provider,
		scope_digest, input_digest, output_schema, max_calls, calls_spent, max_concurrent, expires_at
		FROM capability_grants WHERE grant_id = $1 FOR UPDATE`, m.GrantID).
		Scan(&version, &state, &bindingID, &taskName, &target, &provider,
			&scopeDigest, &inputDigest, &outputSchema, &maxCalls, &callsSpent, &maxConcurrent, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, ErrNoCapability
	}
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: lock capability grant %s: %w", m.GrantID, err)
	}

	now := s.Now().UTC()

	switch m.Action {
	case capwire.MoveApprove, capwire.MoveDeny:
		if m.ExpectedVersion > 0 && version != m.ExpectedVersion {
			return capwire.Receipt{}, fmt.Errorf("store: version %d != expected %d: %w", version, m.ExpectedVersion, ErrCapabilityConflict)
		}
		if m.ScopeDigest != "" && m.ScopeDigest != scopeDigest {
			return capwire.Receipt{}, fmt.Errorf("store: scope digest mismatch: %w", ErrCapabilityConflict)
		}
		if m.InputDigest != "" && m.InputDigest != inputDigest {
			return capwire.Receipt{}, fmt.Errorf("store: input digest mismatch: %w", ErrCapabilityConflict)
		}
		if state != capwire.GrantPending {
			return capwire.Receipt{}, fmt.Errorf("store: cannot %s grant in state %s: %w", m.Action, state, ErrCapabilityState)
		}
		if !expiresAt.After(now) {
			return capwire.Receipt{}, fmt.Errorf("store: grant expired: %w", ErrCapabilityState)
		}
		nextState := capwire.GrantActive
		if m.Action == capwire.MoveDeny {
			nextState = capwire.GrantRevoked
		}
		nextVer := version + 1
		if _, err := tx.Exec(ctx, `UPDATE capability_grants
			SET state = $2, version = $3, reviewer_issuer = $4, reviewer_sub = $5, updated_at = now()
			WHERE grant_id = $1`, m.GrantID, nextState, nextVer, m.ActorIssuer, m.ActorSub); err != nil {
			return capwire.Receipt{}, err
		}
		if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
			GrantID:            m.GrantID,
			Action:             m.Action,
			ActorIssuer:        m.ActorIssuer,
			ActorSub:           m.ActorSub,
			ActorKind:          m.ActorKind,
			RequestID:          m.RequestID,
			ConfirmationDigest: m.ConfirmationDigest,
			Decision:           "allowed",
			Reason:             m.Reason,
			ScopeDigest:        scopeDigest,
			InputDigest:        inputDigest,
		}); err != nil {
			return capwire.Receipt{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return capwire.Receipt{}, err
		}
		return capwire.Receipt{ID: m.GrantID, State: nextState, Version: nextVer, Created: true}, nil

	case capwire.MoveRevoke, capwire.MoveExpire:
		targetState := capwire.GrantRevoked
		if m.Action == capwire.MoveExpire {
			targetState = capwire.GrantExpired
		}
		// Repeated revoke/expire is idempotent and never changes state back.
		if state == capwire.GrantRevoked || (state == capwire.GrantExpired && targetState == capwire.GrantExpired) {
			return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: false}, nil
		}
		nextVer := version + 1
		if _, err := tx.Exec(ctx, `UPDATE capability_grants SET state = $2, version = $3, updated_at = now() WHERE grant_id = $1`,
			m.GrantID, targetState, nextVer); err != nil {
			return capwire.Receipt{}, err
		}
		if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
			GrantID:     m.GrantID,
			Action:      m.Action,
			ActorIssuer: m.ActorIssuer,
			ActorSub:    m.ActorSub,
			ActorKind:   m.ActorKind,
			Decision:    "allowed",
			Reason:      m.Reason,
			ScopeDigest: scopeDigest,
		}); err != nil {
			return capwire.Receipt{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return capwire.Receipt{}, err
		}
		return capwire.Receipt{ID: m.GrantID, State: targetState, Version: nextVer, Created: true}, nil

	case capwire.MoveReserve:
		if m.OperationID == "" || m.ProviderID == "" {
			return capwire.Receipt{}, errors.New("store: reserve requires operationID and providerID")
		}
		// Check if this operationID was already reserved (idempotent replay returns Created == false).
		var opGrant, opProvider string
		err := tx.QueryRow(ctx, `SELECT grant_id, provider_id FROM capability_operations WHERE operation_id = $1`, m.OperationID).
			Scan(&opGrant, &opProvider)
		if err == nil {
			if opGrant != m.GrantID || opProvider != m.ProviderID {
				return capwire.Receipt{}, fmt.Errorf("store: operation %s belongs to another grant or provider: %w", m.OperationID, ErrCapabilityConflict)
			}
			return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: false}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return capwire.Receipt{}, err
		}

		if state != capwire.GrantActive || !expiresAt.After(now) {
			return capwire.Receipt{}, fmt.Errorf("store: grant %s is not active and unexpired: %w", m.GrantID, ErrCapabilityState)
		}
		if m.ProviderID != provider {
			return capwire.Receipt{}, fmt.Errorf("store: provider mismatch: %w", ErrCapabilityConflict)
		}
		if m.ScopeDigest != "" && m.ScopeDigest != scopeDigest {
			return capwire.Receipt{}, fmt.Errorf("store: scope digest mismatch: %w", ErrCapabilityConflict)
		}
		if m.InputDigest != "" && m.InputDigest != inputDigest {
			return capwire.Receipt{}, fmt.Errorf("store: input digest mismatch: %w", ErrCapabilityConflict)
		}
		if callsSpent >= maxCalls {
			return capwire.Receipt{}, fmt.Errorf("store: call budget exhausted (%d/%d): %w", callsSpent, maxCalls, ErrCapabilityState)
		}

		// Block retries while any prior operation for the same (task, binding, target) is unknown.
		var unknownCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM capability_operations op
			JOIN capability_grants g ON g.grant_id = op.grant_id
			WHERE g.task_name = $1 AND g.binding_id = $2 AND g.target = $3 AND op.state = 'unknown'`,
			taskName, bindingID, target).Scan(&unknownCount); err != nil {
			return capwire.Receipt{}, err
		}
		if unknownCount > 0 {
			return capwire.Receipt{}, fmt.Errorf("store: prior operation is unresolved: %w", ErrCapabilityState)
		}

		// Enforce per-target concurrency cap (reserved + unknown hold slots).
		var activeSlots int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM capability_operations op
			JOIN capability_grants g ON g.grant_id = op.grant_id
			WHERE g.target = $1 AND op.state IN ('reserved', 'unknown')`, target).Scan(&activeSlots); err != nil {
			return capwire.Receipt{}, err
		}
		if activeSlots >= maxConcurrent {
			return capwire.Receipt{}, fmt.Errorf("store: target %s concurrency limit reached (%d/%d): %w", target, activeSlots, maxConcurrent, ErrCapabilityState)
		}

		nextVer := version + 1
		if _, err := tx.Exec(ctx, `UPDATE capability_grants SET calls_spent = calls_spent + 1, version = $2, updated_at = now() WHERE grant_id = $1`,
			m.GrantID, nextVer); err != nil {
			return capwire.Receipt{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO capability_operations (operation_id, grant_id, attempt_id, provider_id, state)
			VALUES ($1, $2, $3, $4, 'reserved')`, m.OperationID, m.GrantID, m.AttemptID, m.ProviderID); err != nil {
			return capwire.Receipt{}, err
		}
		if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
			GrantID:     m.GrantID,
			OperationID: m.OperationID,
			Action:      capwire.MoveReserve,
			ActorIssuer: m.ActorIssuer,
			ActorSub:    m.ActorSub,
			ActorKind:   m.ActorKind,
			Decision:    "allowed",
			ScopeDigest: scopeDigest,
			InputDigest: inputDigest,
		}); err != nil {
			return capwire.Receipt{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return capwire.Receipt{}, err
		}
		return capwire.Receipt{ID: m.GrantID, State: state, Version: nextVer, Created: true}, nil

	case capwire.MoveComplete, capwire.MoveUnknown, capwire.MoveReconcile, capwire.MoveHold:
		if m.OperationID == "" {
			return capwire.Receipt{}, errors.New("store: operation outcome requires operationID")
		}
		var opState, opProvider, opAttempt, opFindingDigest string
		err := tx.QueryRow(ctx, `SELECT state, provider_id, attempt_id, finding_digest
			FROM capability_operations WHERE operation_id = $1 AND grant_id = $2 FOR UPDATE`,
			m.OperationID, m.GrantID).Scan(&opState, &opProvider, &opAttempt, &opFindingDigest)
		if errors.Is(err, pgx.ErrNoRows) {
			return capwire.Receipt{}, ErrNoCapability
		}
		if err != nil {
			return capwire.Receipt{}, err
		}
		if m.ProviderID != "" && m.ProviderID != opProvider {
			return capwire.Receipt{}, fmt.Errorf("store: provider mismatch on operation %s: %w", m.OperationID, ErrCapabilityConflict)
		}
		if opAttempt != "" && m.AttemptID != "" && m.AttemptID != opAttempt {
			return capwire.Receipt{}, fmt.Errorf("store: attempt mismatch on operation %s: %w", m.OperationID, ErrCapabilityConflict)
		}

		nextOpState := m.OutcomeState
		switch m.Action {
		case capwire.MoveUnknown:
			nextOpState = capwire.OpUnknown
		case capwire.MoveHold:
			nextOpState = capwire.OpHeld
		case capwire.MoveComplete, capwire.MoveReconcile:
			if nextOpState == "" {
				nextOpState = capwire.OpCompleted
			}
		}

		// Idempotent replay of identical terminal state; reject conflicting terminal transitions.
		if opState == capwire.OpCompleted || opState == capwire.OpFailed || opState == capwire.OpHeld || opState == capwire.OpCancelled {
			if opState == nextOpState && opFindingDigest == m.FindingDigest {
				return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: false}, nil
			}
			return capwire.Receipt{}, fmt.Errorf("store: conflicting terminal state for operation %s (%s vs %s): %w", m.OperationID, opState, nextOpState, ErrCapabilityConflict)
		}
		if m.Action == capwire.MoveReconcile && opState != capwire.OpUnknown && opState != capwire.OpReserved {
			return capwire.Receipt{}, fmt.Errorf("store: cannot reconcile operation in state %s: %w", opState, ErrCapabilityState)
		}
		if nextOpState != capwire.OpCompleted && m.FindingDigest != "" {
			return capwire.Receipt{}, fmt.Errorf("store: non-completed operation cannot carry a finding digest: %w", ErrCapabilityConflict)
		}
		if m.Schema != "" && m.Schema != outputSchema {
			return capwire.Receipt{}, fmt.Errorf("store: finding schema %q != grant output %q: %w", m.Schema, outputSchema, ErrCapabilityConflict)
		}

		// Execution state updates independently of grant revocation (never reactivates a revoked grant).
		if _, err := tx.Exec(ctx, `UPDATE capability_operations
			SET state = $3, attempt_id = CASE WHEN attempt_id = '' THEN $4 ELSE attempt_id END,
			    reason = $5, correlation_id = $6, schema_id = $7, finding_digest = $8, updated_at = now()
			WHERE operation_id = $1 AND grant_id = $2`,
			m.OperationID, m.GrantID, nextOpState, m.AttemptID, m.Reason, m.CorrelationID, m.Schema, m.FindingDigest); err != nil {
			return capwire.Receipt{}, err
		}
		if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
			GrantID:       m.GrantID,
			OperationID:   m.OperationID,
			Action:        m.Action,
			ActorIssuer:   m.ActorIssuer,
			ActorSub:      m.ActorSub,
			ActorKind:     m.ActorKind,
			Decision:      "recorded",
			Reason:        m.Reason,
			ScopeDigest:   scopeDigest,
			InputDigest:   inputDigest,
			CorrelationID: m.CorrelationID,
			OutcomeState:  nextOpState,
			FindingDigest: m.FindingDigest,
		}); err != nil {
			return capwire.Receipt{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return capwire.Receipt{}, err
		}
		return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: true}, nil

	default:
		return capwire.Receipt{}, fmt.Errorf("store: unknown capability move action %q", m.Action)
	}
}

func loadGrantReceiptTx(ctx context.Context, tx pgx.Tx, grantID string) (capwire.Receipt, error) {
	var r capwire.Receipt
	err := tx.QueryRow(ctx, `SELECT grant_id, state, version FROM capability_grants WHERE grant_id = $1`, grantID).
		Scan(&r.ID, &r.State, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, ErrNoCapability
	}
	return r, err
}
