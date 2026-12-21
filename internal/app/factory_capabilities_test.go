// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"testing"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/factory/capability"
	"github.com/Smana/maku/internal/factory/config"
)

func TestCapabilityWiringOffByDefault(t *testing.T) {
	cfg := &config.Config{}
	if ln := buildCapabilityListener(cfg, &capability.Coordinator{}, nil); ln != nil {
		t.Fatalf("expected nil listener when unconfigured, got %+v", ln)
	}
	pool := newProviderPool(func() *config.Config { return cfg })
	if _, ok := pool.For("aws-prod"); ok {
		t.Fatal("expected !ok for unconfigured provider")
	}
	enrolled := map[string]string{}
	cfg.CapabilityTargets = map[string]config.CapabilityTarget{
		"payments-prod": {
			Provider:      "aws-prod",
			Origin:        "https://cap.example.test:8443",
			PeerIdentity:  "spiffe://cluster.local/ns/maku/sa/cap",
			Environment:   capwire.EnvProduction,
			MappingDigest: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			MaxConcurrent: 1,
		},
	}
	cfg.Capabilities = map[string]config.CapabilityBinding{
		"payments-health-v1": {
			Repository:     "acme/payments-api",
			Target:         "payments-prod",
			Operation:      capwire.OpDatabaseHealth,
			Allow:          []string{"payments-team"},
			Approval:       capwire.ApprovalPreauthorized,
			Output:         capwire.SchemaHealthStatusV1,
			Audience:       capwire.AudienceRoomHistoryV1,
			MaxCalls:       1,
			MaxConcurrent:  1,
			MaxResultBytes: 256,
		},
	}
	enrollConfiguredCapabilities(t.Context(), cfg, func(_ context.Context, id, digest string) error {
		enrolled[id] = digest
		return nil
	}, nil)
	if len(enrolled) != 1 || enrolled["payments-health-v1"] == "" {
		t.Fatalf("enrolled = %+v", enrolled)
	}
}
