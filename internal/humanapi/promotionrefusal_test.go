// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
)

// CS2: a refusal names every blocker, Unchecked beside the others.
func TestPromotionRefusalNamesUnchecked(t *testing.T) {
	w := httptest.NewRecorder()
	promotionRefusal(w, evidence.Evidence{Drill: evidence.DrillPassed, Blockers: []string{config.ReasonUnchecked}}, 5)
	if !strings.Contains(w.Body.String(), `"blockers":["below_minimum","Unchecked"]`) {
		t.Fatal(w.Body.String())
	}
}
