// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"strings"
	"testing"
)

// skill is the built-in class of skill requests (skills design D15): no repository may declare it.
func TestTheSkillClassNameIsReserved(t *testing.T) {
	var got []string
	ValidateClass("skill", Class{}, func(format string, a ...any) { got = append(got, fmt.Sprintf(format, a...)) })
	if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "reserved") {
		t.Fatalf("problems %q, want the reserved name", got)
	}
}
