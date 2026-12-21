// SPDX-License-Identifier: Apache-2.0

package capwire

// Ledger transition actions accepted by MoveCapability and ReleaseCapability.
const (
	MoveApprove   = "approve"
	MoveDeny      = "deny"
	MoveReserve   = "reserve"
	MoveComplete  = "complete"
	MoveUnknown   = "unknown"
	MoveReconcile = "reconcile"
	MoveHold      = "hold"
	MoveRevoke    = "revoke"
	MoveExpire    = "expire"
	MoveRelease   = "release"
)

// Move requests one atomic state transition on a capability grant or operation.
type Move struct {
	GrantID            string `json:"grantID"`
	ExpectedVersion    int    `json:"expectedVersion,omitempty"`
	Action             string `json:"action"`
	ActorIssuer        string `json:"actorIssuer,omitempty"`
	ActorSub           string `json:"actorSub,omitempty"`
	ActorKind          string `json:"actorKind"`
	RequestID          string `json:"requestID,omitempty"`
	ConfirmationDigest string `json:"confirmationDigest,omitempty"`
	OperationID        string `json:"operationID,omitempty"`
	AttemptID          string `json:"attemptID,omitempty"`
	ProviderID         string `json:"providerID,omitempty"`
	InputDigest        string `json:"inputDigest,omitempty"`
	ScopeDigest        string `json:"scopeDigest,omitempty"`
	Reason             string `json:"reason,omitempty"`
	CorrelationID      string `json:"correlationID,omitempty"`
	OutcomeState       string `json:"outcomeState,omitempty"`
	Schema             string `json:"schema,omitempty"`
	FindingDigest      string `json:"findingDigest,omitempty"`
	Destination        string `json:"destination,omitempty"`
}
