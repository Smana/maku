// SPDX-License-Identifier: Apache-2.0

// Package service implements the reference capability provider's HTTP mTLS handler, idempotent
// operation journal, expiring private evidence store, and 10-second renewal / 30-second hard
// lease supervisor.
package service

import (
	"errors"
	"sync"

	"github.com/Smana/maku/internal/capwire"
)

// ErrDigestMismatch is returned when a duplicate operation ID carries different bound digests.
var ErrDigestMismatch = errors.New("provider journal: operation ID already bound to another request")

type journalEntry struct {
	grantID       string
	requestDigest string
	result        capwire.Result
}

// Journal stores operation status keyed by operation ID with request-digest pinning and tracks
// cancelled grants so late or duplicate deliveries never restart work.
type Journal struct {
	mu       sync.Mutex
	entries  map[string]journalEntry
	canceled map[string]bool
}

// NewJournal creates an empty operation journal.
func NewJournal() *Journal {
	return &Journal{
		entries:  map[string]journalEntry{},
		canceled: map[string]bool{},
	}
}

// ReserveOrGet inserts a new reserved entry for operationID pinned to requestDigest. If the
// operation already exists with the same digest, it returns the stored result and created=false;
// if the digest differs, it returns ErrDigestMismatch.
func (j *Journal) ReserveOrGet(grantID, operationID, requestDigest string) (capwire.Result, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if existing, ok := j.entries[operationID]; ok {
		if existing.grantID != grantID || existing.requestDigest != requestDigest {
			return capwire.Result{}, false, ErrDigestMismatch
		}
		return existing.result, false, nil
	}
	if j.canceled[grantID] {
		return capwire.Result{OperationID: operationID, State: capwire.OpCancelled, Reason: "grant_cancelled"}, false, nil
	}
	initial := capwire.Result{OperationID: operationID, State: capwire.OpReserved}
	j.entries[operationID] = journalEntry{
		grantID:       grantID,
		requestDigest: requestDigest,
		result:        initial,
	}
	return initial, true, nil
}

// SetResult records a settled result for an existing operation.
func (j *Journal) SetResult(operationID string, res capwire.Result) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e, ok := j.entries[operationID]
	if !ok {
		return
	}
	e.result = res
	j.entries[operationID] = e
}

// Get returns the recorded result for operationID.
func (j *Journal) Get(operationID string) (capwire.Result, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e, ok := j.entries[operationID]
	if !ok {
		return capwire.Result{}, false
	}
	return e.result, true
}

// CancelGrant records a durable stop for grantID so no future operation under that grant can start.
func (j *Journal) CancelGrant(grantID string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.canceled[grantID] = true
}

// IsGrantCancelled reports whether grantID has been cancelled.
func (j *Journal) IsGrantCancelled(grantID string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.canceled[grantID]
}
