// SPDX-License-Identifier: Apache-2.0

package service

import (
	"sync"
	"time"
)

type evidenceEntry struct {
	data      any
	expiresAt time.Time
}

// EvidenceStore holds raw provider samples privately with mandatory TTL expiration.
// Raw entries are never serialized into broker or room responses.
type EvidenceStore struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]evidenceEntry
}

// NewEvidenceStore creates a private expiring evidence store using now as its clock.
func NewEvidenceStore(now func() time.Time) *EvidenceStore {
	if now == nil {
		now = time.Now
	}
	return &EvidenceStore{now: now, entries: map[string]evidenceEntry{}}
}

// Put stores private evidence for operationID with a mandatory expiration ttl.
func (s *EvidenceStore) Put(operationID string, data any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	s.entries[operationID] = evidenceEntry{
		data:      data,
		expiresAt: s.now().UTC().Add(ttl),
	}
}

// Get returns non-expired private evidence for operationID, purging expired records first.
func (s *EvidenceStore) Get(operationID string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	e, ok := s.entries[operationID]
	if !ok {
		return nil, false
	}
	return e.data, true
}

// Purge deletes all entries whose expiration deadline has passed.
func (s *EvidenceStore) Purge() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.purgeLocked()
}

func (s *EvidenceStore) purgeLocked() int {
	now := s.now().UTC()
	removed := 0
	for id, e := range s.entries {
		if !e.expiresAt.After(now) {
			delete(s.entries, id)
			removed++
		}
	}
	return removed
}
