// SPDX-License-Identifier: Apache-2.0

package capwire

import "time"

// Capability grant states in the broker ledger.
const (
	GrantPending = "pending"
	GrantActive  = "active"
	GrantRevoked = "revoked"
	GrantExpired = "expired"
)

// Capability operation states in the broker ledger.
const (
	OpReserved  = "reserved"
	OpCompleted = "completed"
	OpFailed    = "failed"
	OpUnknown   = "unknown"
	OpHeld      = "held"
	OpCancelled = "cancelled"
)

// Proposal submits an eligible resolved Grant to the broker ledger for persistence and
// idempotent grant creation.
type Proposal struct {
	Grant         Grant     `json:"grant"`
	RequestID     string    `json:"requestID"`
	OriginIssuer  string    `json:"originIssuer"`
	OriginSub     string    `json:"originSub"`
	OriginKind    string    `json:"originKind"`
	BindingID     string    `json:"bindingID"`
	ReviewedMerge string    `json:"reviewedMerge,omitempty"`
	ReviewedAt    time.Time `json:"reviewedAt,omitempty"`
}

// Receipt is the broker ledger's atomic transition result. Created is true only when this call
// won the transition rather than replaying an existing record.
type Receipt struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Version int    `json:"version"`
	Created bool   `json:"created"`
}

// OperationRecord is one reserved or settled provider operation under a grant.
type OperationRecord struct {
	OperationID   string    `json:"operationID"`
	AttemptID     string    `json:"attemptID,omitempty"`
	ProviderID    string    `json:"providerID"`
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	CorrelationID string    `json:"correlationID,omitempty"`
	Schema        string    `json:"schema,omitempty"`
	FindingDigest string    `json:"findingDigest,omitempty"`
	Released      bool      `json:"released,omitempty"`
	ReleasedSeq   int64     `json:"releasedSeq,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Record is the persisted view of one capability grant and its operations.
type Record struct {
	Grant      Grant             `json:"grant"`
	Receipt    Receipt           `json:"receipt"`
	Reviewer   *Subject          `json:"reviewer,omitempty"`
	CallsSpent int               `json:"callsSpent"`
	Operations []OperationRecord `json:"operations,omitempty"`
	CreatedAt  time.Time         `json:"createdAt"`
	UpdatedAt  time.Time         `json:"updatedAt"`
}

// AuditEvent is one immutable audit record written to capability_audit.
type AuditEvent struct {
	ID                 int64     `json:"id"`
	GrantID            string    `json:"grantID"`
	OperationID        string    `json:"operationID,omitempty"`
	Action             string    `json:"action"`
	ActorIssuer        string    `json:"actorIssuer,omitempty"`
	ActorSub           string    `json:"actorSub,omitempty"`
	ActorKind          string    `json:"actorKind"`
	RequestID          string    `json:"requestID,omitempty"`
	ConfirmationDigest string    `json:"confirmationDigest,omitempty"`
	Decision           string    `json:"decision"`
	Reason             string    `json:"reason,omitempty"`
	ScopeDigest        string    `json:"scopeDigest,omitempty"`
	InputDigest        string    `json:"inputDigest,omitempty"`
	CorrelationID      string    `json:"correlationID,omitempty"`
	OutcomeState       string    `json:"outcomeState,omitempty"`
	FindingDigest      string    `json:"findingDigest,omitempty"`
	Destination        string    `json:"destination,omitempty"`
	At                 time.Time `json:"at"`
}
