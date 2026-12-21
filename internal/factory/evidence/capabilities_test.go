// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/fence"
)

func TestCapabilityPromotionRoundTrip(t *testing.T) {
	before := []byte(`factory: production
hardening:
  minAuthorTrust: approved
mergePolicies:
  - name: docs-links
    mode: shadow
capabilities:
  - payments-health-v1
  - billing-health-v2
`)
	beforeIDs, err := fence.CapabilityIDs(before)
	if err != nil {
		t.Fatalf("before CapabilityIDs: %v", err)
	}
	after, line, err := Propose(before, "docs-links")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if line <= 0 {
		t.Fatalf("line = %d, want > 0", line)
	}
	afterIDs, err := fence.CapabilityIDs(after)
	if err != nil {
		t.Fatalf("after CapabilityIDs: %v", err)
	}
	if !reflect.DeepEqual(beforeIDs, afterIDs) {
		t.Fatalf("capabilities changed across promotion: got %v, want %v", afterIDs, beforeIDs)
	}
	want := strings.Replace(string(before), "mode: shadow", "mode: live", 1)
	if string(after) != want {
		t.Fatalf("Propose changed more than mode:\ngot:\n%s\nwant:\n%s", after, want)
	}
}
