// SPDX-License-Identifier: Apache-2.0

package app

import (
	"strings"
	"testing"
)

// The usage sends a reader to the documentation site: a docs/ path of the repository opens nothing.
func TestTheUsageLinksTheSite(t *testing.T) {
	if !strings.Contains(makuUsage, "https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked") {
		t.Error("the usage does not link the merge policy words on the site")
	}
	if strings.Contains(makuUsage, ".md#") {
		t.Error("the usage names a Markdown path of the repository")
	}
}
