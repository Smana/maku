// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"sync"
)

// The bounds of diffCache.
const (
	diffCacheEntries    = 64
	diffCacheBytes      = 32 << 20
	diffCacheEntryBytes = 2 << 20
)

// diffCache keeps the diffs of the heads whose tasks wait on a check, so a waiting task reads its
// head's diff once, not on every pass (MS3), and parses it once. It is bounded in entries and in bytes,
// the oldest out first, and keeps no diff over diffCacheEntryBytes. A miss reads again. The gate drops a
// head once its task no longer waits.
// The zero value is ready to use.
type diffCache struct {
	mu    sync.Mutex
	items map[string]parsedDiff
	order []string // the keys, oldest first
	bytes int
}

func (c *diffCache) get(key string) (parsedDiff, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.items[key]
	return d, ok
}

// put keeps d under key, which names a commit: a key already held keeps the diff it has, and a diff too
// large is not kept.
func (c *diffCache) put(key string, d parsedDiff) {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := diffSize(d)
	if _, ok := c.items[key]; ok || size > diffCacheEntryBytes {
		return
	}
	if c.items == nil {
		c.items = map[string]parsedDiff{}
	}
	c.items[key], c.order, c.bytes = d, append(c.order, key), c.bytes+size
	for len(c.order) > diffCacheEntries || c.bytes > diffCacheBytes {
		c.remove(c.order[0])
	}
}

// drop forgets key, if it is held.
func (c *diffCache) drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; ok {
		c.remove(key)
	}
}

// remove takes out a held key, under the lock.
func (c *diffCache) remove(key string) {
	c.bytes -= diffSize(c.items[key])
	delete(c.items, key)
	c.order = slices.DeleteFunc(c.order, func(k string) bool { return k == key })
}

// diffSize is the bytes of text a diff holds.
func diffSize(d parsedDiff) int {
	n := 0
	for _, side := range []map[string]string{d.Base, d.Head} {
		for _, text := range side {
			n += len(text)
		}
	}
	return n
}
