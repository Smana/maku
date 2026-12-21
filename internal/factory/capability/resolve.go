// SPDX-License-Identifier: Apache-2.0

// Package capability resolves external capability eligibility, coordinates mTLS provider
// dispatch and online redemption, and enforces 30-second leases and recovery.
package capability

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

// Typed resolution errors callers map to HTTP status codes without leaking target metadata.
var (
	ErrDenied      = errors.New("capability request denied")
	ErrUnavailable = errors.New("capability prerequisites unavailable")
	ErrNotFound    = errors.New("capability not found")
	ErrConflict    = errors.New("capability conflict")
)

// Facts holds the live, server-verified inputs required to decide whether Subject may request
// Binding on a task. Missing or unverifiable facts fail closed.
type Facts struct {
	Factory     string
	Subject     capwire.Subject
	Binding     capwire.Binding
	Proof       capwire.Proof
	ProofValid  bool
	RepoAccess  bool
	RoomAccess  bool
	TaskLive    bool
	RoomOpen    bool
	KillSwitch  bool
	Outcome     string
	Workflow    string
	Scope       capwire.Scope
	Inputs      map[string]string
	RunDeadline time.Time
	// KnownBinding reports whether a sibling ID listed in Proof resolves for this repository.
	KnownBinding func(id string) bool
}

// Resolve evaluates eligibility against verified live facts and returns a bounded, non-executable
// proposed Grant. Phase 2 persists the grant and assigns its opaque ID.
func Resolve(f Facts, now time.Time) (capwire.Grant, error) {
	if f.KillSwitch {
		return capwire.Grant{}, ErrUnavailable
	}
	if !f.ProofValid || f.Factory == "" {
		return capwire.Grant{}, ErrDenied
	}
	if f.Subject.Kind != "human" || f.Subject.Sponsored || f.Subject.Issuer == "" || f.Subject.Sub == "" {
		return capwire.Grant{}, ErrDenied
	}
	if !f.RepoAccess || !f.RoomAccess || !f.TaskLive || !f.RoomOpen {
		return capwire.Grant{}, ErrDenied
	}
	if f.Proof.Factory != f.Factory {
		return capwire.Grant{}, ErrDenied
	}
	if f.Binding.ID == "" || f.Scope.BindingID != f.Binding.ID {
		return capwire.Grant{}, ErrDenied
	}
	if !strings.EqualFold(f.Binding.Repository, f.Scope.Repository) {
		return capwire.Grant{}, ErrDenied
	}
	if f.Scope.Task == "" || f.Scope.TaskUID == "" || f.Scope.Room == "" || f.Scope.RoomUID == "" {
		return capwire.Grant{}, ErrDenied
	}
	if f.Scope.Target != f.Binding.Target ||
		f.Scope.Provider != f.Binding.TargetSpec.Provider ||
		f.Scope.Environment != f.Binding.TargetSpec.Environment ||
		f.Scope.Operation != f.Binding.Operation ||
		f.Scope.Audience != f.Binding.Audience {
		return capwire.Grant{}, ErrDenied
	}
	if f.Binding.Audience != capwire.AudienceRoomHistoryV1 {
		return capwire.Grant{}, ErrDenied
	}
	spec, ok := capwire.LookupOperation(f.Binding.Operation)
	if !ok {
		return capwire.Grant{}, ErrDenied
	}
	if f.Binding.TargetSpec.Environment == capwire.EnvProduction && !spec.AllowProduction {
		return capwire.Grant{}, ErrDenied
	}
	if spec.RequiresCommit && !capwire.ValidCommitSHA(f.Inputs["commit"]) {
		return capwire.Grant{}, ErrDenied
	}

	// Verify the requested ID is opted in on the reviewed default branch and no opted-in ID is unknown.
	if !slices.Contains(f.Proof.IDs, f.Binding.ID) {
		return capwire.Grant{}, ErrDenied
	}
	if f.KnownBinding != nil {
		for _, id := range f.Proof.IDs {
			if !f.KnownBinding(id) {
				return capwire.Grant{}, ErrDenied
			}
		}
	}

	// Optional UX filters: outcome / workflow (never merge-policy taskClass).
	if len(f.Binding.Outcomes) > 0 {
		outcome := f.Outcome
		if outcome == "" {
			outcome = "change"
		}
		if !slices.Contains(f.Binding.Outcomes, outcome) {
			return capwire.Grant{}, ErrDenied
		}
	}
	if len(f.Binding.Workflows) > 0 && !slices.Contains(f.Binding.Workflows, f.Workflow) {
		return capwire.Grant{}, ErrDenied
	}

	if !canRequest(f.Subject, f.Binding) {
		return capwire.Grant{}, ErrDenied
	}

	if f.Binding.MaxDuration <= 0 || f.Binding.MaxCalls < 1 || f.Binding.MaxConcurrent < 1 || f.Binding.MaxResultBytes < 1 {
		return capwire.Grant{}, ErrDenied
	}
	expiresAt := now.UTC().Add(f.Binding.MaxDuration)
	if !f.RunDeadline.IsZero() && f.RunDeadline.Before(expiresAt) {
		expiresAt = f.RunDeadline.UTC()
	}
	if !expiresAt.After(now.UTC()) {
		return capwire.Grant{}, ErrDenied
	}

	inputs := make(map[string]string, len(f.Inputs))
	for k, v := range f.Inputs {
		inputs[k] = v
	}

	return capwire.Grant{
		Scope:          f.Scope,
		Requester:      f.Subject,
		Inputs:         inputs,
		ScopeDigest:    capwire.ScopeDigest(f.Binding),
		InputDigest:    capwire.InputDigest(f.Scope, inputs),
		Approval:       f.Binding.Approval,
		ReviewGroups:   slices.Clone(f.Binding.Review),
		Output:         f.Binding.Output,
		MaxDuration:    f.Binding.MaxDuration,
		MaxCalls:       f.Binding.MaxCalls,
		MaxConcurrent:  f.Binding.MaxConcurrent,
		MaxResultBytes: f.Binding.MaxResultBytes,
		ExpiresAt:      expiresAt,
	}, nil
}

// CanRequest reports whether subject matches binding's allow groups or allowUsers.
func CanRequest(subject capwire.Subject, binding capwire.Binding) bool {
	return canRequest(subject, binding)
}

func canRequest(subject capwire.Subject, binding capwire.Binding) bool {
	if subject.Kind != "human" || subject.Sponsored || subject.Issuer == "" || subject.Sub == "" {
		return false
	}
	if subject.InAnyGroup(binding.Allow) {
		return true
	}
	if slices.Contains(binding.AllowUsers, subject.Sub) || slices.Contains(binding.AllowUsers, subject.Issuer+"|"+subject.Sub) {
		return true
	}
	return false
}

// ResolveEvent evaluates an automated event-intake trigger from an allowlisted system principal
// against a pre-authorized, read-only diagnostic binding (never review or code-executing ops).
func ResolveEvent(f Facts, now time.Time) (capwire.Grant, error) {
	if f.KillSwitch {
		return capwire.Grant{}, ErrUnavailable
	}
	if !f.ProofValid || f.Factory == "" || f.Proof.Factory != f.Factory {
		return capwire.Grant{}, ErrDenied
	}
	if f.Subject.Kind != "system" || f.Subject.Issuer == "" || f.Subject.Sub == "" {
		return capwire.Grant{}, ErrDenied
	}
	if !f.TaskLive || !f.RoomOpen {
		return capwire.Grant{}, ErrDenied
	}
	spec, ok := capwire.LookupOperation(f.Binding.Operation)
	if !ok || spec.RequiresCommit || f.Binding.Approval != capwire.ApprovalPreauthorized {
		return capwire.Grant{}, ErrDenied
	}
	if !slices.Contains(f.Proof.IDs, f.Binding.ID) {
		return capwire.Grant{}, ErrDenied
	}
	if f.Binding.MaxDuration <= 0 || f.Binding.MaxCalls < 1 || f.Binding.MaxConcurrent < 1 || f.Binding.MaxResultBytes < 1 {
		return capwire.Grant{}, ErrDenied
	}
	expiresAt := now.UTC().Add(f.Binding.MaxDuration)
	inputs := make(map[string]string, len(f.Inputs))
	for k, v := range f.Inputs {
		inputs[k] = v
	}
	return capwire.Grant{
		Scope:          f.Scope,
		Requester:      f.Subject,
		Inputs:         inputs,
		ScopeDigest:    capwire.ScopeDigest(f.Binding),
		InputDigest:    capwire.InputDigest(f.Scope, inputs),
		Approval:       capwire.ApprovalPreauthorized,
		Output:         f.Binding.Output,
		MaxDuration:    f.Binding.MaxDuration,
		MaxCalls:       f.Binding.MaxCalls,
		MaxConcurrent:  f.Binding.MaxConcurrent,
		MaxResultBytes: f.Binding.MaxResultBytes,
		ExpiresAt:      expiresAt,
	}, nil
}

// CanReview reports whether subject belongs to binding's configured review groups.
// Under independent_review, the reviewer must belong to independentReview and must NOT belong
// to the binding's allow groups (enforcing independent cross-team/cross-account separation).
func CanReview(subject capwire.Subject, binding capwire.Binding) bool {
	if subject.Kind != "human" || subject.Sponsored || subject.Issuer == "" || subject.Sub == "" {
		return false
	}
	if binding.Approval == capwire.ApprovalIndependentReview {
		return subject.InAnyGroup(binding.IndependentReview) && !subject.InAnyGroup(binding.Allow)
	}
	return subject.InAnyGroup(binding.Review)
}
