// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import "testing"

func TestParseChildOfIgnoresCase(t *testing.T) {
	for label, want := range map[string]int{"factory/child-of:#7": 7, "Factory/Child-Of:#7": 7, "factory/child-of:#07": 0, "factory/ready": 0} {
		if n, ok := ParseChildOf(label); n != want || ok != (want > 0) {
			t.Errorf("%s: %d %v", label, n, ok)
		}
	}
}
