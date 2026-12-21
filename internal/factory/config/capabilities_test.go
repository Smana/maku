// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

const goodCapTargets = `
capabilityTargets:
  payments-prod:
    provider: aws-prod
    origin: https://cap-aws-prod.maku-system.svc.cluster.local:8443
    peerIdentity: spiffe://cluster.local/ns/maku-system/sa/cap-aws-prod
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`

func TestCapabilityCatalog(t *testing.T) {
	t.Run("minimal 5-line binding fills safe defaults", func(t *testing.T) {
		raw := good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
`
		cfg, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		b, ok := cfg.Capability("payments-health-v1")
		if !ok {
			t.Fatal("Capability(payments-health-v1) not found")
		}
		if b.Approval != capwire.ApprovalPreauthorized ||
			b.Output != capwire.SchemaHealthStatusV1 ||
			b.Audience != capwire.AudienceRoomHistoryV1 ||
			b.MaxDuration != 5*time.Minute ||
			b.MaxCalls != 1 ||
			b.MaxConcurrent != 1 ||
			b.MaxResultBytes != 256 ||
			b.TargetSpec.MaxConcurrent != 1 ||
			b.TargetSpec.EvidenceRetention != 24*time.Hour {
			t.Fatalf("unexpected defaults: %+v", b)
		}
		if got := cfg.CapabilitiesForRepo("smana/cloud-native-ref"); len(got) != 1 || got[0].ID != "payments-health-v1" {
			t.Fatalf("CapabilitiesForRepo = %+v", got)
		}
	})

	t.Run("review approval mode with optional filters", func(t *testing.T) {
		raw := good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    approval: review
    review: [payments-oncall]
    outcomes: [report, change]
    workflows: [standard]
    maxDuration: 3m
    maxCalls: 2
`
		cfg, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		b, ok := cfg.Capability("payments-health-v1")
		if !ok {
			t.Fatal("binding missing")
		}
		if b.Approval != capwire.ApprovalReview || b.MaxDuration != 3*time.Minute || b.MaxCalls != 2 {
			t.Fatalf("unexpected binding: %+v", b)
		}
	})

	t.Run("absent capabilities yields none", func(t *testing.T) {
		cfg, err := Parse([]byte(good))
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		if _, ok := cfg.Capability("payments-health-v1"); ok {
			t.Fatal("expected !ok when absent")
		}
	})

	badCases := map[string]string{
		"duplicate target key": good + `
capabilityTargets:
  payments-prod:
    provider: aws-prod
    origin: https://cap.example.test:8443
    peerIdentity: spiffe://cluster.local/ns/maku/sa/cap
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
  payments-prod:
    provider: aws-prod
    origin: https://cap.example.test:8443
    peerIdentity: spiffe://cluster.local/ns/maku/sa/cap
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`,
		"duplicate binding field": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    maxCalls: 1
    maxCalls: 2
`,
		"wrong case key": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    Allow: [payments-team]
`,
		"trailing yaml document": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
---
extra: true
`,
		"unknown target": good + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: missing-prod
    operation: database.health
    allow: [payments-team]
`,
		"unknown operation": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: infra.apply
    allow: [payments-team]
`,
		"review without review group": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    approval: review
`,
		"repository-readers audience rejected": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    audience: repository-readers
`,
		"maxCalls over ceiling": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    maxCalls: 99
`,
		"non-https origin": good + `
capabilityTargets:
  payments-prod:
    provider: aws-prod
    origin: http://cap.example.test:8443
    peerIdentity: spiffe://cluster.local/ns/maku/sa/cap
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`,
		"inline credentials in origin": good + `
capabilityTargets:
  payments-prod:
    provider: aws-prod
    origin: https://user:pass@cap.example.test:8443
    peerIdentity: spiffe://cluster.local/ns/maku/sa/cap
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`,
		"unlisted repository": good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: other/repo
    target: payments-prod
    operation: database.health
    allow: [payments-team]
`,
		"unversioned binding id": good + goodCapTargets + `
capabilities:
  payments-health:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
`,
	}

	for name, raw := range badCases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(raw)); err == nil {
				t.Fatalf("Parse succeeded for %s, want error", name)
			}
		})
	}
}

func TestCapabilityScopeDigestStability(t *testing.T) {
	base := good + goodCapTargets + `
capabilities:
  payments-health-v1:
    repository: Smana/cloud-native-ref
    target: payments-prod
    operation: database.health
    allow: [payments-team]
    maxDuration: 5m
`
	tuned := strings.Replace(base, "maxDuration: 5m", "maxDuration: 3m", 1)
	remapped := strings.Replace(base,
		"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1)

	cBase, err := Parse([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	cTuned, err := Parse([]byte(tuned))
	if err != nil {
		t.Fatal(err)
	}
	cRemapped, err := Parse([]byte(remapped))
	if err != nil {
		t.Fatal(err)
	}
	bBase, _ := cBase.Capability("payments-health-v1")
	bTuned, _ := cTuned.Capability("payments-health-v1")
	bRemapped, _ := cRemapped.Capability("payments-health-v1")

	if capwire.ScopeDigest(bBase) != capwire.ScopeDigest(bTuned) {
		t.Fatal("tightening maxDuration must not invalidate ScopeDigest")
	}
	if capwire.ScopeDigest(bBase) == capwire.ScopeDigest(bRemapped) {
		t.Fatal("remapped target must change ScopeDigest")
	}
}
