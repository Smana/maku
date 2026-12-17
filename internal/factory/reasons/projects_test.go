// SPDX-License-Identifier: Apache-2.0

package reasons

import (
	"strings"
	"testing"
)

// The refusal an umbrella's trigger label gets says what the issue is and what to label instead.
func TestProjectUmbrellaSaysWhatToLabelInstead(t *testing.T) {
	w := For("project_umbrella")
	if !strings.Contains(w.Long, "umbrella") || !strings.Contains(w.Next, "sub-issue") {
		t.Fatalf("project_umbrella = %+v", w)
	}
}
