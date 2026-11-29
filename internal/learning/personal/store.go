// SPDX-License-Identifier: Apache-2.0

// Package personal implements strictly opt-in, owner-only personal presentation preferences
// without shared behavior leakage (Q7, Q23, PR 9 Task 10). Personal memory is keyed strictly by
// verified OIDC subject, defaults to off, affects presentation and interaction only, is subordinate
// to repository correctness and task instructions, and hard-deletes with no user-readable shadow
// copy left behind.
package personal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Allow-listed presentation and interaction preference categories (Q23, PR 9 Task 10).
// Personal memory never stores repository lessons, reviewer standards, merge decisions,
// factory adaptations, or federation edges.
const (
	CategoryOutputVerbosity  = "output_verbosity"
	CategoryDiffFormat       = "diff_format"
	CategorySummaryStyle     = "summary_style"
	CategoryNotificationTone = "notification_tone"
)

// Hard bounds and mandatory subordination metadata for personal presentation blocks.
const (
	MaxValueBytes       = 512
	MaxBlockPreferences = 4
	MaxBlockBytes       = 2 << 10 // 2 KiB

	// ViewerScope identifies the presentation-only personal scope on resolved viewer blocks.
	ViewerScope = "personal_presentation_only"

	// SubordinationNotice is attached to every resolved viewer preference block so callers and
	// prompts always treat personal preferences as presentation-only and strictly subordinate.
	SubordinationNotice = "Personal presentation preferences only (owner-scoped). " +
		"Strictly subordinate to repository correctness, platform controls, shared review standards, " +
		"and task instructions; never override correctness, checks, or shared behavior."
)

// Sentinel errors returned by personal memory operations.
var (
	// ErrPersonalNotOptedIn is returned when recording a preference for an owner who has not
	// explicitly opted in to personal memory capture (default is off).
	ErrPersonalNotOptedIn = errors.New("personal: personal_memory_not_opted_in")

	// ErrOwnerOnly is returned whenever a caller attempts to access, search, modify, or delete
	// personal memory owned by another subject, or supplies a missing or non-human subject.
	ErrOwnerOnly = errors.New("personal: personal_memory_owner_only")

	// ErrSharedBehaviorRefused is returned whenever a preference category, value, or consumer
	// attempts to store or reference shared repository lessons, reviewer standards, merge
	// decisions, factory adaptations, or federation edges.
	ErrSharedBehaviorRefused = errors.New("personal: shared_behavior_refused")

	// ErrNotFound is returned when a requested preference does not exist for the owner.
	ErrNotFound = errors.New("personal: preference_not_found")

	// ErrInvalidPreference is returned when a preference has an empty or oversized value.
	ErrInvalidPreference = errors.New("personal: invalid_preference")
)

var allowedCategories = []string{
	CategoryDiffFormat,
	CategoryNotificationTone,
	CategoryOutputVerbosity,
	CategorySummaryStyle,
}

// AllowedCategories returns a fresh sorted slice of the allow-listed presentation categories.
func AllowedCategories() []string {
	return slices.Clone(allowedCategories)
}

// IsAllowedCategory reports whether category is one of the allow-listed presentation categories.
func IsAllowedCategory(category string) bool {
	return slices.Contains(allowedCategories, category)
}

// OptInState records an owner's explicit opt-in consent for personal memory capture.
// OptedIn defaults to false.
type OptInState struct {
	OwnerSubject string    `json:"ownerSubject"`
	OptedIn      bool      `json:"optedIn"`
	UpdatedAt    time.Time `json:"updatedAt,omitempty"`
}

// Preference is one owner-scoped, presentation-only personal preference.
type Preference struct {
	ID           string    `json:"id"`
	OwnerSubject string    `json:"ownerSubject"`
	Category     string    `json:"category"`
	Value        string    `json:"value"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Store is the persistence contract required by Service. Implementations must partition every
// read, write, and delete strictly by ownerSubject and hard-delete preferences without retaining
// any user-readable shadow copy.
type Store interface {
	GetOptIn(ctx context.Context, ownerSubject string) (OptInState, error)
	SetOptIn(ctx context.Context, state OptInState) error
	GetPreference(ctx context.Context, ownerSubject, id string) (Preference, error)
	ListPreferences(ctx context.Context, ownerSubject string) ([]Preference, error)
	UpsertPreference(ctx context.Context, pref Preference) (Preference, error)
	DeletePreference(ctx context.Context, ownerSubject, id string) error
	DeleteAllPreferences(ctx context.Context, ownerSubject string) (int, error)
}

// MemoryStore is a race-safe in-memory Store that partitions preferences strictly by ownerSubject
// and physically deletes entries with zero tombstone or shadow retention.
type MemoryStore struct {
	mu    sync.RWMutex
	optIn map[string]OptInState
	prefs map[string]map[string]Preference // ownerSubject -> preference ID -> Preference
}

// NewMemoryStore constructs an empty MemoryStore where every owner defaults to opted out.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		optIn: map[string]OptInState{},
		prefs: map[string]map[string]Preference{},
	}
}

// GetOptIn returns the stored OptInState for ownerSubject, defaulting OptedIn to false.
func (m *MemoryStore) GetOptIn(ctx context.Context, ownerSubject string) (OptInState, error) {
	if err := ctx.Err(); err != nil {
		return OptInState{}, fmt.Errorf("get opt-in: %w", err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if st, ok := m.optIn[ownerSubject]; ok {
		return st, nil
	}
	return OptInState{OwnerSubject: ownerSubject, OptedIn: false}, nil
}

// SetOptIn persists the owner's explicit opt-in consent state.
func (m *MemoryStore) SetOptIn(ctx context.Context, state OptInState) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("set opt-in: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.optIn[state.OwnerSubject] = state
	return nil
}

// GetPreference returns the preference id owned by ownerSubject, or ErrNotFound.
func (m *MemoryStore) GetPreference(ctx context.Context, ownerSubject, id string) (Preference, error) {
	if err := ctx.Err(); err != nil {
		return Preference{}, fmt.Errorf("get preference: %w", err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ownerPrefs, ok := m.prefs[ownerSubject]
	if !ok {
		return Preference{}, ErrNotFound
	}
	pref, ok := ownerPrefs[id]
	if !ok {
		return Preference{}, ErrNotFound
	}
	return pref, nil
}

// ListPreferences returns all live preferences owned by ownerSubject sorted by Category then ID.
func (m *MemoryStore) ListPreferences(ctx context.Context, ownerSubject string) ([]Preference, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list preferences: %w", err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ownerPrefs := m.prefs[ownerSubject]
	out := make([]Preference, 0, len(ownerPrefs))
	for _, p := range ownerPrefs {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Preference) int {
		if c := cmp.Compare(a.Category, b.Category); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

// UpsertPreference stores pref under pref.OwnerSubject. If the owner already holds a preference
// for pref.Category, that entry is updated in place keeping its existing ID and CreatedAt.
func (m *MemoryStore) UpsertPreference(ctx context.Context, pref Preference) (Preference, error) {
	if err := ctx.Err(); err != nil {
		return Preference{}, fmt.Errorf("upsert preference: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ownerPrefs, ok := m.prefs[pref.OwnerSubject]
	if !ok {
		ownerPrefs = map[string]Preference{}
		m.prefs[pref.OwnerSubject] = ownerPrefs
	}
	for existingID, existing := range ownerPrefs {
		if existing.Category == pref.Category {
			pref.ID = existingID
			pref.CreatedAt = existing.CreatedAt
			ownerPrefs[existingID] = pref
			return pref, nil
		}
	}
	ownerPrefs[pref.ID] = pref
	return pref, nil
}

// DeletePreference hard-deletes preference id for ownerSubject without leaving a shadow copy.
func (m *MemoryStore) DeletePreference(ctx context.Context, ownerSubject, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete preference: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ownerPrefs, ok := m.prefs[ownerSubject]
	if !ok {
		return ErrNotFound
	}
	if _, exists := ownerPrefs[id]; !exists {
		return ErrNotFound
	}
	delete(ownerPrefs, id)
	if len(ownerPrefs) == 0 {
		delete(m.prefs, ownerSubject)
	}
	return nil
}

// DeleteAllPreferences hard-deletes every preference owned by ownerSubject without leaving any
// shadow copy, returning the number of deleted entries.
func (m *MemoryStore) DeleteAllPreferences(ctx context.Context, ownerSubject string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("delete all preferences: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ownerPrefs, ok := m.prefs[ownerSubject]
	if !ok {
		return 0, nil
	}
	count := len(ownerPrefs)
	delete(m.prefs, ownerSubject)
	return count, nil
}
