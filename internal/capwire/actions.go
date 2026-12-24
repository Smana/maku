// SPDX-License-Identifier: Apache-2.0

package capwire

import "time"

// Human web action kinds accepted by POST /v1/tasks/{task}/capabilities and POST /api/rooms/{id}/capabilities.
const (
	ActionList    = "list"
	ActionRequest = "request"
	ActionApprove = "approve"
	ActionReject  = "reject"
	ActionStop    = "stop"
)

// Action is one verified human web request on a room's capabilities. Request, approve, and reject
// carry a factory-signed Proof bound to the exact actor, room, binding/grant, digests, and expiry.
type Action struct {
	Kind      string            `json:"kind"`
	RequestID string            `json:"requestID,omitempty"`
	Room      string            `json:"room,omitempty"`
	Run       string            `json:"run,omitempty"`
	BindingID string            `json:"bindingID,omitempty"`
	GrantID   string            `json:"grantID,omitempty"`
	Version   int               `json:"version,omitempty"`
	Inputs    map[string]string `json:"inputs,omitempty"`
	ExpiresAt time.Time         `json:"expiresAt,omitzero"`
	Proof     string            `json:"proof,omitempty"`
}

// ActionItem describes one server-eligible capability action for the current viewer in a room.
// For pre-authorized zero-input checks, Preview is pre-signed so the UI executes in one click.
// When an eligible caller cannot run the action right now, DisabledReason explains why in plain words.
type ActionItem struct {
	BindingID      string  `json:"bindingID"`
	Operation      string  `json:"operation"`
	Target         string  `json:"target"`
	Environment    string  `json:"environment"`
	Approval       string  `json:"approval"`
	ActionLabel    string  `json:"actionLabel"`
	Summary        string  `json:"summary"`
	Audience       string  `json:"audience"`
	DisabledReason string  `json:"disabledReason,omitempty"`
	Preview        *Action `json:"preview,omitempty"`
}

// GrantView is a caller-filtered view of one grant in the current room.
type GrantView struct {
	GrantID        string    `json:"grantID"`
	BindingID      string    `json:"bindingID"`
	Operation      string    `json:"operation"`
	Target         string    `json:"target"`
	Environment    string    `json:"environment"`
	State          string    `json:"state"`
	Version        int       `json:"version"`
	CallsSpent     int       `json:"callsSpent"`
	MaxCalls       int       `json:"maxCalls"`
	RequestedBy    string    `json:"requestedBy,omitempty"`
	Audience       string    `json:"audience"`
	ScopeDigest    string    `json:"scopeDigest"`
	InputDigest    string    `json:"inputDigest"`
	ExpiresAt      time.Time `json:"expiresAt"`
	CanApprove     bool      `json:"canApprove,omitempty"`
	CanStop        bool      `json:"canStop,omitempty"`
	ApprovePreview *Action   `json:"approvePreview,omitempty"`
	RejectPreview  *Action   `json:"rejectPreview,omitempty"`
	LatestStatus   string    `json:"latestStatus,omitempty"`
	LatestReason   string    `json:"latestReason,omitempty"`
	// ActionLabel names the check in words (LookupOperation), as ActionItem's does.
	ActionLabel string `json:"actionLabel,omitempty"`
}

// View is the server-computed capability view returned to the room UI.
type View struct {
	Actions []ActionItem `json:"actions"`
	Grants  []GrantView  `json:"grants"`
	Receipt *Receipt     `json:"receipt,omitempty"`
	Message string       `json:"message,omitempty"`
}

// PendingReview describes one pending capability approval eligible for the current caller, used
// to surface capability reviews natively inside Maku's Needs you inbox.
type PendingReview struct {
	GrantID     string    `json:"grantID"`
	Room        string    `json:"room"`
	Repository  string    `json:"repository"`
	BindingID   string    `json:"bindingID"`
	Operation   string    `json:"operation"`
	Target      string    `json:"target"`
	Environment string    `json:"environment"`
	What        string    `json:"what"`
	Why         string    `json:"why,omitempty"`
	RequestedBy string    `json:"requestedBy,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
	CreatedAt   time.Time `json:"createdAt"`
}
