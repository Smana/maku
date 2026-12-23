// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"sync"

	"github.com/Smana/maku/internal/factory/forge"
)

// The bounds of diffCache.
const (
	diffCacheEntries = 64
	diffCacheBytes   = 32 << 20
)

// diffCache keeps the diffs of the heads whose tasks wait on a check, so a waiting task reads its
// head's diff once, not on every pass (MS3). It is bounded in entries and in bytes, the oldest out
// first; the newest is kept whatever its size. A miss, after a restart or an eviction, reads again.
// The zero value is ready to use.
type diffCache struct {
	mu    sync.Mutex
	items map[string]forge.Diff
	order []string // the keys, oldest first
	bytes int
}

func (c *diffCache) get(key string) (forge.Diff, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.items[key]
	return d, ok
}

// put keeps d under key, which names a commit: a key already held keeps the diff it has.
func (c *diffCache) put(key string, d forge.Diff) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; ok {
		return
	}
	if c.items == nil {
		c.items = map[string]forge.Diff{}
	}
	c.items[key], c.order, c.bytes = d, append(c.order, key), c.bytes+diffSize(d)
	for len(c.order) > 1 && (len(c.order) > diffCacheEntries || c.bytes > diffCacheBytes) {
		oldest := c.order[0]
		c.bytes -= diffSize(c.items[oldest])
		delete(c.items, oldest)
		c.order = c.order[1:]
	}
}

// diffSize is the bytes of text a diff holds.
func diffSize(d forge.Diff) int {
	n := 0
	for _, side := range []map[string]string{d.Base, d.Head} {
		for _, text := range side {
			n += len(text)
		}
	}
	return n
}
