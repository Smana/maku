// SPDX-License-Identifier: Apache-2.0

package configsource

import (
	"testing"

	"github.com/Smana/maku/internal/learning/adapt"
)

func TestLearningVariantCacheKeepsLastGoodOnMalformedPointer(t *testing.T) {
	cache := NewLearningVariantCache(adapt.NewVariantLoader(nil, 4))
	if err := cache.Refresh(t.Context(), "Smana/maku", "Smana/maku|charts|implementer", "refs/heads/main", "", "", []string{".maku/learning/**"}); err == nil {
		t.Fatal("expected mutable ref refusal")
	}
	if _, ok := cache.Served("Smana/maku|charts|implementer"); ok {
		t.Fatal("malformed pointer must not populate served cache")
	}
}
