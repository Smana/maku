// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"strings"
	"testing"
)

// CS6: every refusal of `maku policy wrong` says what happened.
func TestWrongRefusalsHaveWords(t *testing.T) {
	for reason, says := range map[string]string{
		"wrong_reason_not_posted": "the call is recorded, but its reason was not posted: run the command again",
		"not_a_maintainer":        "only a listed maintainer of the repository, with write on it, may do this",
		"wrong_failed":            "", "wrong_not_merged": "", "wrong_no_connection": "", "reason_required": "", "reason_too_long": "",
	} {
		got := Explain(reason)
		if !strings.Contains(got, ": ") || !strings.Contains(got, says) {
			t.Errorf("%s: %q", reason, got)
		}
	}
}
