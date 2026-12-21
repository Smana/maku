// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCapabilityIsolation proves that coding pods and network policies never receive capability
// provider endpoints, cloud metadata routes, cloud IAM credentials, or capability grants.
func TestCapabilityIsolation(t *testing.T) {
	r := run("run-abcdefgh")
	cfg := testConfig(t)
	pod := Pod(r, cfg, testModel, "abcdefgh")

	for _, c := range pod.Spec.Containers {
		for _, e := range c.Env {
			name := strings.ToUpper(e.Name)
			val := strings.ToLower(e.Value)
			if strings.Contains(name, "AWS_") || strings.Contains(name, "GOOGLE_APPLICATION") ||
				strings.Contains(name, "CAPABILITY") || strings.Contains(val, "169.254.169.254") ||
				strings.Contains(val, "169.254.170.23") || strings.Contains(val, "cap-aws") {
				t.Fatalf("coding container %s leaked cloud/capability env %s=%q", c.Name, e.Name, e.Value)
			}
		}
	}

	cnp := NetworkPolicy(r, cfg, testModel, "abcdefgh")
	if cnp == nil {
		t.Fatal("NetworkPolicy returned nil")
	}
	raw, err := json.Marshal(cnp.Object)
	if err != nil {
		t.Fatal(err)
	}
	rendered := strings.ToLower(string(raw))
	for _, forbidden := range []string{"amazonaws.com", "googleapis.com", "169.254.", "fd00:ec2::", "cap-aws"} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("coding pod network policy permits forbidden cloud/capability target %q", forbidden)
		}
	}
}
