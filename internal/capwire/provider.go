// SPDX-License-Identifier: Apache-2.0

package capwire

import "time"

// Lease and renewal defaults for provider execution.
const (
	DefaultLeaseDuration = 30 * time.Second
	DefaultRenewInterval = 10 * time.Second
	MaxProviderBodyBytes = 32 << 10
)

// Dispatch requests one isolated provider execution of a resolved grant.
type Dispatch struct {
	GrantID       string            `json:"grantID"`
	OperationID   string            `json:"operationID"`
	Scope         Scope             `json:"scope"`
	Inputs        map[string]string `json:"inputs,omitempty"`
	InputDigest   string            `json:"inputDigest"`
	ScopeDigest   string            `json:"scopeDigest"`
	MappingDigest string            `json:"mappingDigest"`
	Deadline      time.Time         `json:"deadline"`
}

// Permit is the factory's online redemption or renewal response authorizing one bounded execution lease.
type Permit struct {
	OperationID    string    `json:"operationID"`
	LeaseUntil     time.Time `json:"leaseUntil"`
	Deadline       time.Time `json:"deadline"`
	MaxResultBytes int       `json:"maxResultBytes"`
}

// RenewRequest asks the factory to renew an active operation's 30-second execution lease.
type RenewRequest struct {
	GrantID     string `json:"grantID"`
	OperationID string `json:"operationID"`
}

// Result is the provider's bounded observation for one operation. FindingBytes carries the exact
// raw UTF-8 JSON bytes (base64-encoded on the wire) without re-serialization.
type Result struct {
	OperationID   string `json:"operationID"`
	AttemptID     string `json:"attemptID,omitempty"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
	CorrelationID string `json:"correlationID,omitempty"`
	Schema        string `json:"schema,omitempty"`
	FindingBytes  []byte `json:"findingBytes,omitempty"`
	FindingDigest string `json:"findingDigest,omitempty"`
}
