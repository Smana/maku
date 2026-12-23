// SPDX-License-Identifier: Apache-2.0

package meaning

import "testing"

func TestAReportedCallHasWords(t *testing.T) {
	if got := WrongKind("reported"); got != "a maintainer reported it as wrong" {
		t.Fatal(got)
	}
}
