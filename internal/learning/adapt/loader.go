// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/Smana/maku/internal/store"
)

// MaxCachedVariants bounds the in-memory exact-hash variant cache.
const MaxCachedVariants = 64

// LoadedVariant is an immutable, verified adaptation bundle ready to serve by exact content SHA.
type LoadedVariant struct {
	Repository string
	ScopeKey   string
	ContentSHA string
	CommitSHA  string
	Kind       string
	Bundle     Bundle
	Record     store.LearningAdaptation
}

// VariantLoader serves promoted adaptation artifacts strictly by exact content SHA, caching
// verified immutable snapshots with bounded memory. A malformed candidate fails closed before
// moving any active pointer and never degrades the currently served stable snapshot (PR 7 Task 4).
type VariantLoader struct {
	Reader PromoterReader
	Cap    int

	mu      sync.RWMutex
	bySHA   map[string]LoadedVariant
	order   []string
	active  map[string]string // scopeKey -> current ContentSHA
	canary  map[string]string // scopeKey -> canary ContentSHA
	prevSHA map[string]string // scopeKey -> previous ContentSHA
}

// NewVariantLoader constructs a bounded exact-hash VariantLoader over reader.
func NewVariantLoader(reader PromoterReader, capEntries int) *VariantLoader {
	if capEntries <= 0 || capEntries > MaxCachedVariants {
		capEntries = MaxCachedVariants
	}
	return &VariantLoader{
		Reader:  reader,
		Cap:     capEntries,
		bySHA:   map[string]LoadedVariant{},
		active:  map[string]string{},
		canary:  map[string]string{},
		prevSHA: map[string]string{},
	}
}

// LoadBySHA resolves an immutable variant strictly by exact ContentSHA. Production never resolves
// a mutable branch name; a cached entry is returned unchanged so old runs keep their pinned hash.
func (l *VariantLoader) LoadBySHA(ctx context.Context, repository, contentSHA string, allowList []string) (LoadedVariant, error) {
	if !contentSHARE.MatchString(contentSHA) {
		return LoadedVariant{}, fmt.Errorf("%w: contentSHA %q must be sha256:<64-hex>", ErrMutableRefRefused, contentSHA)
	}
	cacheKey := repository + "|" + contentSHA
	l.mu.RLock()
	if hit, ok := l.bySHA[cacheKey]; ok {
		l.mu.RUnlock()
		return hit, nil
	}
	l.mu.RUnlock()

	if l.Reader == nil {
		return LoadedVariant{}, errors.New("adapt loader: promoter reader is nil")
	}
	b, row, err := l.Reader.VerifyAdaptation(ctx, repository, contentSHA, allowList)
	if err != nil {
		return LoadedVariant{}, err
	}
	lv := LoadedVariant{
		Repository: repository,
		ScopeKey:   b.ScopeKey,
		ContentSHA: contentSHA,
		CommitSHA:  b.CommitSHA,
		Kind:       b.Kind,
		Bundle:     b,
		Record:     row,
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.bySHA[cacheKey]; !exists {
		if len(l.order) >= l.Cap {
			evict := l.order[0]
			l.order = l.order[1:]
			delete(l.bySHA, evict)
		}
		l.order = append(l.order, cacheKey)
	}
	l.bySHA[cacheKey] = lv
	return lv, nil
}

// SyncPointer validates the target stable (and optional canary) content SHA BEFORE moving the
// served pointer atomically. Any verification failure leaves the previous active pointer untouched.
func (l *VariantLoader) SyncPointer(ctx context.Context, repository, scopeKey, currentSHA, previousSHA, canarySHA string, allowList []string) (LoadedVariant, error) {
	lv, err := l.LoadBySHA(ctx, repository, currentSHA, allowList)
	if err != nil {
		return LoadedVariant{}, err
	}
	if canarySHA != "" {
		if _, err := l.LoadBySHA(ctx, repository, canarySHA, allowList); err != nil {
			return LoadedVariant{}, err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.active[scopeKey] = currentSHA
	l.prevSHA[scopeKey] = previousSHA
	if canarySHA != "" {
		l.canary[scopeKey] = canarySHA
	} else {
		delete(l.canary, scopeKey)
	}
	return lv, nil
}

// Rollback atomically restores the previously pinned content SHA for scopeKey and clears any canary.
func (l *VariantLoader) Rollback(ctx context.Context, repository, scopeKey string, allowList []string) (LoadedVariant, error) {
	l.mu.RLock()
	prev := l.prevSHA[scopeKey]
	l.mu.RUnlock()
	if prev == "" {
		return LoadedVariant{}, fmt.Errorf("%w: no previous SHA for %s", ErrArtifactMissing, scopeKey)
	}
	lv, err := l.LoadBySHA(ctx, repository, prev, allowList)
	if err != nil {
		return LoadedVariant{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.active[scopeKey] = prev
	delete(l.canary, scopeKey)
	return lv, nil
}

// Active returns the currently served exact-hash snapshot for scopeKey, if loaded.
func (l *VariantLoader) Active(repository, scopeKey string) (LoadedVariant, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	sha := l.active[scopeKey]
	if sha == "" {
		return LoadedVariant{}, false
	}
	lv, ok := l.bySHA[repository+"|"+sha]
	return lv, ok
}

// Canary returns the currently served canary exact-hash snapshot for scopeKey, if set.
func (l *VariantLoader) Canary(repository, scopeKey string) (LoadedVariant, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	sha := l.canary[scopeKey]
	if sha == "" {
		return LoadedVariant{}, false
	}
	lv, ok := l.bySHA[repository+"|"+sha]
	return lv, ok
}

// CachedSHAs returns a sorted snapshot of the cached repository|sha keys (for tests/observability).
func (l *VariantLoader) CachedSHAs() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := slices.Clone(l.order)
	slices.Sort(out)
	return out
}
