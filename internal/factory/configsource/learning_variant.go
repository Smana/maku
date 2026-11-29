// SPDX-License-Identifier: Apache-2.0

package configsource

import (
	"context"
	"sync"

	"github.com/Smana/maku/internal/learning/adapt"
)

// LearningVariantCache holds the factory's atomic exact-hash learning variant snapshots beside
// live Repository/Factory config (PR 7 Task 4). A bad candidate never degrades the served snapshot.
type LearningVariantCache struct {
	loader *adapt.VariantLoader
	mu     sync.RWMutex
	served map[string]adapt.LoadedVariant
}

// NewLearningVariantCache constructs a LearningVariantCache over loader.
func NewLearningVariantCache(loader *adapt.VariantLoader) *LearningVariantCache {
	return &LearningVariantCache{
		loader: loader,
		served: map[string]adapt.LoadedVariant{},
	}
}

// Refresh validates and atomically updates scopeKey's served variant snapshot; on error the last
// valid snapshot stays served.
func (c *LearningVariantCache) Refresh(ctx context.Context, repository, scopeKey, currentSHA, previousSHA, canarySHA string, allowList []string) error {
	lv, err := c.loader.SyncPointer(ctx, repository, scopeKey, currentSHA, previousSHA, canarySHA, allowList)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.served[scopeKey] = lv
	c.mu.Unlock()
	return nil
}

// Served returns the last verified exact-hash variant snapshot for scopeKey.
func (c *LearningVariantCache) Served(scopeKey string) (adapt.LoadedVariant, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	lv, ok := c.served[scopeKey]
	return lv, ok
}
