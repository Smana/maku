// SPDX-License-Identifier: Apache-2.0

package api

import (
	"strings"
	"testing"
)

// m2: only a well-formed GitHub login is spliced into the attribution line as a mention.
func TestAmendCommentAttributesOnlyAValidLogin(t *testing.T) {
	if got := amendComment("Smana", 3, "x", "signed"); !strings.HasPrefix(got, "Task amended by @Smana from chat (room event 3):") {
		t.Fatalf("a valid login: %q", got)
	}
	for _, bad := range []string{"evil\n# heading", "a b", "-x", strings.Repeat("a", 40)} {
		got := amendComment(bad, 3, "x", "signed")
		if !strings.HasPrefix(got, "Task amended by a linked GitHub user from chat (room event 3):") || strings.Contains(got, bad) {
			t.Errorf("%q: %q", bad, got)
		}
	}
}
