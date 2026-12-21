// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestTargetIsolation(t *testing.T) {
	t.Run("accepts single-environment target and ignores threshold in MappingDigest", func(t *testing.T) {
		raw := []byte(`
providerID: aws-prod
environment: production
targets:
  payments-prod:
    cloud: aws
    environment: production
    accountOrProject: "123456789012"
    resource: payments-db-prod
    region: eu-west-1
    threshold: 80
    roleOrServiceAccount: arn:aws:iam::123456789012:role/maku-payments-health-ro
`)
		cfg, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		t1 := cfg.Targets["payments-prod"]
		d1 := t1.MappingDigest("payments-prod")
		t2 := t1
		t2.Threshold = 120
		if d2 := t2.MappingDigest("payments-prod"); d1 != d2 {
			t.Fatalf("MappingDigest changed on threshold tune: %s != %s", d1, d2)
		}
		if _, err := cfg.Lookup("payments-prod", "production", d1); err != nil {
			t.Fatalf("Lookup valid target: %v", err)
		}
		if _, err := cfg.Lookup("other-db", "production", d1); err == nil {
			t.Fatal("Lookup unregistered target succeeded, want error")
		}
		if _, err := cfg.Lookup("payments-prod", "staging", d1); err == nil {
			t.Fatal("Lookup cross-environment target succeeded, want error")
		}
	})

	t.Run("rejects cross-environment target in provider config", func(t *testing.T) {
		raw := []byte(`
providerID: aws-staging
environment: staging
targets:
  payments-prod:
    cloud: aws
    environment: production
    accountOrProject: "123456789012"
    resource: payments-db-prod
    region: eu-west-1
    threshold: 80
    roleOrServiceAccount: arn:aws:iam::123456789012:role/maku-payments-health-ro
`)
		if _, err := Parse(raw); err == nil {
			t.Fatal("cross-environment target parsed, want error")
		}
	})
}
