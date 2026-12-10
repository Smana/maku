// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

// withChecks is the list-shaped good with v3 feature 3's repository checks.egress.
func withChecks(t *testing.T, egress string) string {
	t.Helper()
	return strings.Replace(good, "  - name: Smana/cloud-native-ref\n", "  - name: Smana/cloud-native-ref\n    checks: {egress: "+egress+"}\n", 1)
}

func TestChecksEgressIsTheProfileEnumAtMostFourOnce(t *testing.T) {
	for _, tc := range []struct{ egress, want string }{
		{"[pypi, docker]", `"docker" is not a configured egress profile`},
		{"[pypi, pypi]", `"pypi" is not a configured egress profile`},
		{"[pypi, npm, golang, crates, node]", "at most 4 run profiles"},
	} {
		if _, err := Parse([]byte(withChecks(t, tc.egress))); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("egress %s: %v, want %q", tc.egress, err, tc.want)
		}
	}
	if _, err := Parse([]byte(withChecks(t, "[maven, node, npm]"))); err != nil {
		t.Fatalf("maven and node are profiles: %v", err)
	}
	// D1, D2: built-in install profiles are accepted, and the 4-profile cap counts run profiles only.
	if _, err := Parse([]byte(withChecks(t, "[pypi, npm, golang, crates, terraform, opentofu]"))); err != nil {
		t.Fatalf("4 run + 2 install profiles should parse: %v", err)
	}
	// D1: operator-defined platform egress profiles are accepted in checks.egress.
	withCustom := "egressProfiles:\n  anr-charts: install\n" + withChecks(t, "[golang, anr-charts]")
	if _, err := Parse([]byte(withCustom)); err != nil {
		t.Fatalf("custom install profile should parse: %v", err)
	}
	if _, err := Parse([]byte("egressProfiles:\n  bad-kind: maybe\n" + good)); err == nil || !strings.Contains(err.Error(), "egressProfiles.bad-kind") {
		t.Fatalf("bad egressProfiles kind: got %v", err)
	}
	if _, err := Parse([]byte(strings.Replace(withChecks(t, "[pypi]"), "checks: {egress:", "checks: {hosts: [x], egress:", 1))); err == nil {
		t.Fatal("an unknown checks key parsed: the decoder must refuse it")
	}
}
