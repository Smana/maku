// SPDX-License-Identifier: Apache-2.0

// Package capwire defines the platform-free wire types, digests, and strict finding decoders
// shared by the factory, the broker, and isolated capability providers.
package capwire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Built-in operations, finding schemas, audiences, environments, and approval modes.
const (
	OpDatabaseHealth  = "database.health"
	OpLogsRead        = "logs.read"
	OpInfraPlan       = "infra.plan"
	OpIntegrationTest = "integration.test"

	SchemaHealthStatusV1 = "health-status-v1"
	SchemaLogSummaryV1   = "log-summary-v1"
	SchemaPlanSummaryV1  = "plan-summary-v1"
	SchemaTestSummaryV1  = "test-summary-v1"

	AudienceRoomHistoryV1 = "room-history-v1"

	ApprovalPreauthorized     = "preauthorized"
	ApprovalReview            = "review"
	ApprovalIndependentReview = "independent_review"

	EnvSandbox    = "sandbox"
	EnvStaging    = "staging"
	EnvProduction = "production"

	StatusNormal         = "normal"
	StatusAboveThreshold = "above_threshold"
	StatusNoData         = "no_data"
	StatusErrorsDetected = "errors_detected"
	StatusNoChanges      = "no_changes"
	StatusChangesPlanned = "changes_planned"
	StatusError          = "error"
	StatusPassed         = "passed"
	StatusFailed         = "failed"
	StatusErrored        = "errored"

	MaxBindings         = 256
	MaxRepoCapabilities = 32
	MaxFileBytes        = 256 << 10

	DefaultMaxDuration    = 5 * time.Minute
	CeilingMaxDuration    = 20 * time.Minute
	DefaultMaxCalls       = 1
	CeilingMaxCalls       = 10
	DefaultMaxConcurrent  = 1
	CeilingMaxConcurrent  = 4
	DefaultMaxResultBytes = 256
	CeilingMaxResultBytes = 512

	DefaultEvidenceRetention = 24 * time.Hour
	MaxEvidenceRetention     = 7 * 24 * time.Hour
)

var (
	// idRE matches DNS-label capability identifiers ending in -v<positive integer>.
	idRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,58}[a-z0-9])?-v[1-9][0-9]*$`)
	// nameRE matches DNS-label target and provider identifiers.
	nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// digestRE matches sha256:<64 lowercase hex>.
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	// commitSHARE matches a full 40-character lowercase Git commit SHA.
	commitSHARE = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ValidCommitSHA reports whether s is a full 40-character lowercase hex Git commit SHA.
func ValidCommitSHA(s string) bool {
	return commitSHARE.MatchString(s)
}

// ValidID reports whether id is a valid versioned capability binding identifier (e.g. payments-health-v1).
func ValidID(id string) bool {
	return len(id) <= 63 && idRE.MatchString(id)
}

// ValidName reports whether s is a valid DNS-label name for a target or provider.
func ValidName(s string) bool {
	return nameRE.MatchString(s)
}

// ValidDigest reports whether s is a lowercase sha256:<64 hex> digest.
func ValidDigest(s string) bool {
	return digestRE.MatchString(s)
}

// ValidEnvironment reports whether env is one of sandbox, staging, or production.
func ValidEnvironment(env string) bool {
	return env == EnvSandbox || env == EnvStaging || env == EnvProduction
}

// OperationSpec describes the built-in defaults and hard ceilings for a capability operation.
type OperationSpec struct {
	Name                 string
	DefaultOutput        string
	MaxResultBytes       int
	DefaultMaxDuration   time.Duration
	MaxDurationCeiling   time.Duration
	DefaultMaxCalls      int
	MaxCallsCeiling      int
	DefaultMaxConcurrent int
	MaxConcurrentCeiling int
	RequiresCommit       bool
	AllowProduction      bool
	ActionLabel          string
	RequestLabel         string
	SummaryTemplate      string
}

var operations = map[string]OperationSpec{
	OpDatabaseHealth: {
		Name:                 OpDatabaseHealth,
		DefaultOutput:        SchemaHealthStatusV1,
		MaxResultBytes:       DefaultMaxResultBytes,
		DefaultMaxDuration:   DefaultMaxDuration,
		MaxDurationCeiling:   15 * time.Minute,
		DefaultMaxCalls:      DefaultMaxCalls,
		MaxCallsCeiling:      CeilingMaxCalls,
		DefaultMaxConcurrent: DefaultMaxConcurrent,
		MaxConcurrentCeiling: CeilingMaxConcurrent,
		AllowProduction:      true,
		ActionLabel:          "Investigate database health",
		RequestLabel:         "Request database health check",
		SummaryTemplate:      "Check %s database connections — shares normal, above threshold, or no data with this room.",
	},
	OpLogsRead: {
		Name:                 OpLogsRead,
		DefaultOutput:        SchemaLogSummaryV1,
		MaxResultBytes:       512,
		DefaultMaxDuration:   DefaultMaxDuration,
		MaxDurationCeiling:   15 * time.Minute,
		DefaultMaxCalls:      DefaultMaxCalls,
		MaxCallsCeiling:      CeilingMaxCalls,
		DefaultMaxConcurrent: DefaultMaxConcurrent,
		MaxConcurrentCeiling: CeilingMaxConcurrent,
		AllowProduction:      true,
		ActionLabel:          "Check application logs",
		RequestLabel:         "Request application logs check",
		SummaryTemplate:      "Check %s application logs — shares normal, errors detected, or no data with this room.",
	},
	OpInfraPlan: {
		Name:                 OpInfraPlan,
		DefaultOutput:        SchemaPlanSummaryV1,
		MaxResultBytes:       512,
		DefaultMaxDuration:   10 * time.Minute,
		MaxDurationCeiling:   20 * time.Minute,
		DefaultMaxCalls:      DefaultMaxCalls,
		MaxCallsCeiling:      5,
		DefaultMaxConcurrent: DefaultMaxConcurrent,
		MaxConcurrentCeiling: 2,
		RequiresCommit:       true,
		AllowProduction:      true,
		ActionLabel:          "Run infrastructure plan",
		RequestLabel:         "Request infrastructure plan",
		SummaryTemplate:      "Run an isolated Terraform/OpenTofu plan for %s — shares add/change/destroy counts with this room.",
	},
	OpIntegrationTest: {
		Name:                 OpIntegrationTest,
		DefaultOutput:        SchemaTestSummaryV1,
		MaxResultBytes:       512,
		DefaultMaxDuration:   10 * time.Minute,
		MaxDurationCeiling:   20 * time.Minute,
		DefaultMaxCalls:      DefaultMaxCalls,
		MaxCallsCeiling:      5,
		DefaultMaxConcurrent: DefaultMaxConcurrent,
		MaxConcurrentCeiling: 2,
		RequiresCommit:       true,
		AllowProduction:      false,
		ActionLabel:          "Run integration tests",
		RequestLabel:         "Request integration tests",
		SummaryTemplate:      "Run isolated integration tests against %s — shares passed/failed/skipped counts with this room.",
	},
}

// LookupOperation returns the built-in specification for op.
func LookupOperation(op string) (OperationSpec, bool) {
	spec, ok := operations[op]
	return spec, ok
}

// Target is one platform-registered provider target.
type Target struct {
	Name              string        `json:"name"`
	Provider          string        `json:"provider"`
	Origin            string        `json:"origin"`
	PeerIdentity      string        `json:"peerIdentity"`
	Environment       string        `json:"environment"`
	MappingDigest     string        `json:"mappingDigest"`
	MaxConcurrent     int           `json:"maxConcurrent"`
	EvidenceRetention time.Duration `json:"evidenceRetention"`
}

// Binding is a resolved platform capability binding for one repository.
type Binding struct {
	ID                string        `json:"id"`
	Repository        string        `json:"repository"`
	Target            string        `json:"target"`
	TargetSpec        Target        `json:"targetSpec"`
	Operation         string        `json:"operation"`
	Allow             []string      `json:"allow,omitempty"`
	AllowUsers        []string      `json:"allowUsers,omitempty"`
	Approval          string        `json:"approval"`
	Review            []string      `json:"review,omitempty"`
	IndependentReview []string      `json:"independentReview,omitempty"`
	Outcomes          []string      `json:"outcomes,omitempty"`
	Workflows         []string      `json:"workflows,omitempty"`
	Output            string        `json:"output"`
	Audience          string        `json:"audience"`
	MaxDuration       time.Duration `json:"maxDuration"`
	MaxCalls          int           `json:"maxCalls"`
	MaxConcurrent     int           `json:"maxConcurrent"`
	MaxResultBytes    int           `json:"maxResultBytes"`
}

// Scope pins one capability request to a concrete repository, task, room, run, and target.
type Scope struct {
	Repository  string `json:"repository"`
	Task        string `json:"task"`
	TaskUID     string `json:"taskUID"`
	Room        string `json:"room"`
	RoomUID     string `json:"roomUID"`
	Run         string `json:"run,omitempty"`
	RunUID      string `json:"runUID,omitempty"`
	BindingID   string `json:"bindingID"`
	Environment string `json:"environment"`
	Target      string `json:"target"`
	Provider    string `json:"provider"`
	Operation   string `json:"operation"`
	Audience    string `json:"audience"`
}

// Subject is a verified human or system caller.
type Subject struct {
	Issuer    string   `json:"issuer"`
	Sub       string   `json:"sub"`
	Kind      string   `json:"kind"`
	Groups    []string `json:"groups,omitempty"`
	Sponsored bool     `json:"sponsored,omitempty"`
}

// ActorKey returns the canonical issuer-qualified subject key.
func (s Subject) ActorKey() string {
	return s.Issuer + "\x00" + s.Sub
}

// InAnyGroup reports whether s belongs to any group in allowed (exact match).
func (s Subject) InAnyGroup(allowed []string) bool {
	for _, g := range s.Groups {
		if slices.Contains(allowed, g) {
			return true
		}
	}
	return false
}

// ScopeDigest computes the canonical SHA-256 digest of a binding's trust-widening boundary.
// Widening repository, target, environment, resource mapping, peer identity, operation, approval
// floor, output schema, or audience changes the digest and requires a new versioned ID. Routine
// operational tuning (provider alert thresholds, tightening maxDuration/maxCalls, cert rotation)
// keeps the same digest.
func ScopeDigest(b Binding) string {
	type canonical struct {
		ID            string `json:"id"`
		Repository    string `json:"repository"`
		Target        string `json:"target"`
		Provider      string `json:"provider"`
		PeerIdentity  string `json:"peerIdentity"`
		Environment   string `json:"environment"`
		MappingDigest string `json:"mappingDigest"`
		Operation     string `json:"operation"`
		Approval      string `json:"approval"`
		Output        string `json:"output"`
		Audience      string `json:"audience"`
	}
	c := canonical{
		ID:            b.ID,
		Repository:    strings.ToLower(b.Repository),
		Target:        b.Target,
		Provider:      b.TargetSpec.Provider,
		PeerIdentity:  b.TargetSpec.PeerIdentity,
		Environment:   b.TargetSpec.Environment,
		MappingDigest: b.TargetSpec.MappingDigest,
		Operation:     b.Operation,
		Approval:      b.Approval,
		Output:        b.Output,
		Audience:      b.Audience,
	}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
