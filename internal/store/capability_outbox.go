// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// OutboxCapacity caps pending capability audit outbox entries. When full, low-priority rows
// shed while high-priority outcomes, revocations, and releases are preserved.
const OutboxCapacity = 10_000

// CapabilityAuditOutboxEntry is one pending external audit export item.
type CapabilityAuditOutboxEntry struct {
	ID        int64           `json:"id"`
	AuditID   int64           `json:"auditID"`
	Priority  int16           `json:"priority"`
	Payload   json.RawMessage `json:"payload"`
	Attempts  int             `json:"attempts"`
	CreatedAt time.Time       `json:"createdAt"`
}

// EnqueueCapabilityAuditOutboxTx inserts one audit event into capability_audit_outbox inside tx,
// applying capacity backpressure that preserves priority-2 outcomes and revocations.
func EnqueueCapabilityAuditOutboxTx(ctx context.Context, tx pgx.Tx, auditID int64, priority int16, payload []byte) error {
	if priority != 2 {
		priority = 1
	}
	var pending int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM capability_audit_outbox WHERE delivered_at IS NULL`).Scan(&pending); err != nil {
		return err
	}
	if pending >= OutboxCapacity {
		if priority == 1 {
			return nil // shed low-priority event to preserve room for outcomes/revocations
		}
		// Evict oldest low-priority entry to preserve high-priority outcome/revocation.
		_, _ = tx.Exec(ctx, `DELETE FROM capability_audit_outbox WHERE id IN (
			SELECT id FROM capability_audit_outbox WHERE delivered_at IS NULL AND priority = 1 ORDER BY id ASC LIMIT 1
		)`)
	}
	_, err := tx.Exec(ctx, `INSERT INTO capability_audit_outbox (audit_id, priority, payload) VALUES ($1, $2, $3)`, auditID, priority, payload)
	return err
}

// NextCapabilityAuditOutbox returns up to limit pending outbox entries due at or before now,
// ordered by priority DESC then id ASC.
func (s *Store) NextCapabilityAuditOutbox(ctx context.Context, now time.Time, limit int) ([]CapabilityAuditOutboxEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id, audit_id, priority, payload, attempts, created_at
		FROM capability_audit_outbox
		WHERE delivered_at IS NULL AND next_attempt_at <= $1
		ORDER BY priority DESC, id ASC
		LIMIT $2`, now.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CapabilityAuditOutboxEntry
	for rows.Next() {
		var e CapabilityAuditOutboxEntry
		if err := rows.Scan(&e.ID, &e.AuditID, &e.Priority, &e.Payload, &e.Attempts, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MarkCapabilityAuditDelivered marks the given outbox IDs delivered at now.
func (s *Store) MarkCapabilityAuditDelivered(ctx context.Context, ids []int64, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE capability_audit_outbox SET delivered_at = $1 WHERE id = ANY($2)`, now.UTC(), ids)
	return err
}

// RetryCapabilityAuditOutbox increments attempts and defers delivery until nextAttempt.
func (s *Store) RetryCapabilityAuditOutbox(ctx context.Context, id int64, nextAttempt time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE capability_audit_outbox SET attempts = attempts + 1, next_attempt_at = $1 WHERE id = $2`, nextAttempt.UTC(), id)
	return err
}
