// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
)

// ReleaseCapability atomically verifies that the grant is still active and unexpired, the
// operation completed with a matching finding digest, and the destination room matches the grant's
// bound room, then appends one broker-authored capability_finding event to the room log in the
// same PostgreSQL transaction. Duplicate releases for the same operation ID are idempotent.
func (s *Store) ReleaseCapability(ctx context.Context, m capwire.Move, f capwire.Finding, sentence string) (capwire.Receipt, error) {
	if m.GrantID == "" || m.OperationID == "" || f.Digest == "" || sentence == "" {
		return capwire.Receipt{}, errors.New("store: release requires grantID, operationID, finding, and sentence")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: begin capability release: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		version                                                        int
		state, bindingID, roomID, target, env, operation, outputSchema string
		audience, scopeDigest, inputDigest                             string
		expiresAt                                                      time.Time
	)
	err = tx.QueryRow(ctx, `SELECT version, state, binding_id, room_id, target, environment, operation,
		output_schema, audience, scope_digest, input_digest, expires_at
		FROM capability_grants WHERE grant_id = $1 FOR UPDATE`, m.GrantID).
		Scan(&version, &state, &bindingID, &roomID, &target, &env, &operation,
			&outputSchema, &audience, &scopeDigest, &inputDigest, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, ErrNoCapability
	}
	if err != nil {
		return capwire.Receipt{}, err
	}
	if audience != capwire.AudienceRoomHistoryV1 {
		return capwire.Receipt{}, fmt.Errorf("store: audience %q not permitted for room release: %w", audience, ErrCapabilityConflict)
	}
	if m.Destination != "" && m.Destination != roomID {
		return capwire.Receipt{}, fmt.Errorf("store: destination %q != grant room %q: %w", m.Destination, roomID, ErrCapabilityConflict)
	}
	if f.Schema != outputSchema {
		return capwire.Receipt{}, fmt.Errorf("store: finding schema %q != grant output %q: %w", f.Schema, outputSchema, ErrCapabilityConflict)
	}

	var opState, opDigest string
	var released bool
	err = tx.QueryRow(ctx, `SELECT state, finding_digest, released
		FROM capability_operations WHERE operation_id = $1 AND grant_id = $2 FOR UPDATE`,
		m.OperationID, m.GrantID).Scan(&opState, &opDigest, &released)
	if errors.Is(err, pgx.ErrNoRows) {
		return capwire.Receipt{}, ErrNoCapability
	}
	if err != nil {
		return capwire.Receipt{}, err
	}
	if released {
		if opDigest != f.Digest {
			return capwire.Receipt{}, fmt.Errorf("store: operation %s already released with another finding: %w", m.OperationID, ErrCapabilityConflict)
		}
		return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: false}, nil
	}
	if state != capwire.GrantActive || !expiresAt.After(s.Now().UTC()) {
		return capwire.Receipt{}, fmt.Errorf("store: cannot release under %s/expired grant: %w", state, ErrCapabilityState)
	}
	if opState != capwire.OpCompleted {
		return capwire.Receipt{}, fmt.Errorf("store: cannot release operation in state %s: %w", opState, ErrCapabilityState)
	}
	if opDigest == "" || opDigest != f.Digest {
		return capwire.Receipt{}, fmt.Errorf("store: finding digest does not match recorded operation outcome: %w", ErrCapabilityConflict)
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(m.GrantID + ":" + m.OperationID))
	originSeq := int64(h.Sum64() & 0x7fffffffffffffff)
	if originSeq == 0 {
		originSeq = 1
	}

	draft := envelope.Draft{
		RoomID: roomID,
		Actor:  envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"},
		Type:   envelope.Message,
		Origin: envelope.OriginBroker,
		// Deterministic idempotency key per operation so duplicate releases never double-append.
		OriginClient: "broker:capability:" + m.GrantID,
		OriginSeq:    originSeq,
		Payload: envelope.Must(envelope.MessagePayload{
			Kind:     envelope.KindCapabilityFinding,
			Text:     sentence,
			Delivery: envelope.DeliveryNone,
			CapabilityFinding: &envelope.CapabilityFindingRecord{
				GrantID:       m.GrantID,
				OperationID:   m.OperationID,
				BindingID:     bindingID,
				Operation:     operation,
				Target:        target,
				Environment:   env,
				Schema:        f.Schema,
				Status:        f.Status,
				FindingDigest: f.Digest,
			},
		}),
	}
	ev, _, err := s.appendTx(ctx, tx, draft, fence{}, false)
	if err != nil {
		return capwire.Receipt{}, fmt.Errorf("store: append capability finding to room %s: %w", roomID, err)
	}

	if _, err := tx.Exec(ctx, `UPDATE capability_operations SET released = true, released_seq = $3, updated_at = now()
		WHERE operation_id = $1 AND grant_id = $2`, m.OperationID, m.GrantID, ev.Seq); err != nil {
		return capwire.Receipt{}, err
	}
	if err := insertCapabilityAuditTx(ctx, tx, capwire.AuditEvent{
		GrantID:       m.GrantID,
		OperationID:   m.OperationID,
		Action:        capwire.MoveRelease,
		ActorIssuer:   m.ActorIssuer,
		ActorSub:      m.ActorSub,
		ActorKind:     m.ActorKind,
		Decision:      "allowed",
		ScopeDigest:   scopeDigest,
		InputDigest:   inputDigest,
		FindingDigest: f.Digest,
		Destination:   roomID,
	}); err != nil {
		return capwire.Receipt{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return capwire.Receipt{}, err
	}
	return capwire.Receipt{ID: m.GrantID, State: state, Version: version, Created: true}, nil
}
