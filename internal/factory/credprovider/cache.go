// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
)

// refreshWithin re-mints a cached token when less than this duration remains
// before expiry, matching minter.RunTokens.
const refreshWithin = 10 * time.Minute

type cachedToken struct {
	value     string
	expiresAt time.Time
}

type runLock struct {
	mu   sync.Mutex
	refs int
}

type tokenCache struct {
	mu      sync.Mutex
	entries map[string]cachedToken
	locks   map[string]*runLock
}

func (c *tokenCache) lockRun(runID string) func() {
	c.mu.Lock()
	if c.locks == nil {
		c.locks = map[string]*runLock{}
	}
	lk := c.locks[runID]
	if lk == nil {
		lk = &runLock{}
		c.locks[runID] = lk
	}
	lk.refs++
	c.mu.Unlock()

	lk.mu.Lock()
	return func() {
		lk.mu.Unlock()
		c.mu.Lock()
		lk.refs--
		if lk.refs == 0 {
			delete(c.locks, runID)
		}
		c.mu.Unlock()
	}
}

func (c *tokenCache) getOrMint(ctx context.Context, runID string, now time.Time, mintFn func(context.Context) (forge.Token, error)) (string, error) {
	unlock := c.lockRun(runID)
	defer unlock()

	c.mu.Lock()
	entry, ok := c.entries[runID]
	c.mu.Unlock()
	if ok && entry.value != "" && entry.expiresAt.Sub(now) > refreshWithin {
		return entry.value, nil
	}

	tok, err := mintFn(ctx)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]cachedToken{}
	}
	c.entries[runID] = cachedToken{value: tok.Value, expiresAt: tok.ExpiresAt}
	c.mu.Unlock()
	return tok.Value, nil
}

func (c *tokenCache) revokeRun(ctx context.Context, runID string, revoker TokenMinter) {
	unlock := c.lockRun(runID)
	defer unlock()

	c.mu.Lock()
	entry, ok := c.entries[runID]
	if ok {
		delete(c.entries, runID)
	}
	c.mu.Unlock()

	if ok && entry.value != "" && revoker != nil {
		_ = revoker.Revoke(ctx, entry.value)
	}
}

func (c *tokenCache) runIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Collect(maps.Keys(c.entries))
}
