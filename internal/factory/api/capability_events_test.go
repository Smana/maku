// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
)

func TestCapabilityEventIntakeAllowlistAndDedup(t *testing.T) {
	env, _, coord := setupCapAPIEnv(t)
	cfg := env.srv.Cfg.(*config.Config)
	cfg.CapabilityTargets["prod-orders-db"] = config.CapabilityTarget{
		Provider:      "aws-diag",
		Origin:        "https://diag.example",
		PeerIdentity:  "spiffe://maku/ns/maku-providers/sa/aws-diag",
		Environment:   capwire.EnvProduction,
		MappingDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		MaxConcurrent: 2,
	}
	cfg.Capabilities["prod-rds-health-v1"] = cfg.Capabilities["prod-rds-health"]
	cfg.Capabilities["prod-rds-reviewed-v1"] = cfg.Capabilities["prod-rds-reviewed"]
	cfg.CapabilityEvents = []config.CapabilityEventRule{
		{Principal: "system:runlore", BindingID: "prod-rds-health-v1", AlertNames: []string{"RDSHighConnections"}},
		{Principal: "system:runlore", BindingID: "prod-rds-reviewed-v1"},
	}
	tokens := env.srv.Auth.(actTokens)
	tokens["runlore"] = authn.Principal{Kind: envelope.ActorSystem, ID: "system:runlore", Sub: "runlore", Internal: true}
	tokens["other-sys"] = authn.Principal{Kind: envelope.ActorSystem, ID: "system:other", Sub: "other"}
	origProof := env.srv.Capabilities.ReviewedProof
	env.srv.Capabilities.ReviewedProof = func(ctx context.Context, repo string, m []string) (capwire.Proof, error) {
		p, err := origProof(ctx, repo, m)
		p.IDs = append(p.IDs, "prod-rds-health-v1", "prod-rds-reviewed-v1")
		return p, err
	}

	post := func(tok string, body api.CapabilityEventRequest) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/capability-events", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// Human token refused.
	if rec := post("alice", api.CapabilityEventRequest{EventID: "e1", Task: "3buqdlot", BindingID: "prod-rds-health-v1", AlertName: "RDSHighConnections"}); rec.Code != http.StatusForbidden {
		t.Fatalf("human caller = %d, want 403", rec.Code)
	}
	// Non-allowlisted system principal refused.
	if rec := post("other-sys", api.CapabilityEventRequest{EventID: "e1", Task: "3buqdlot", BindingID: "prod-rds-health-v1", AlertName: "RDSHighConnections"}); rec.Code != http.StatusForbidden {
		t.Fatalf("unlisted system = %d, want 403", rec.Code)
	}
	// Wrong alert name refused.
	if rec := post("runlore", api.CapabilityEventRequest{EventID: "e1", Task: "3buqdlot", BindingID: "prod-rds-health-v1", AlertName: "OtherAlert"}); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong alert = %d, want 403", rec.Code)
	}
	// Review-required binding refused for automated event intake.
	if rec := post("runlore", api.CapabilityEventRequest{EventID: "e2", Task: "3buqdlot", BindingID: "prod-rds-reviewed-v1"}); rec.Code != http.StatusForbidden {
		t.Fatalf("reviewed binding = %d, want 403", rec.Code)
	}
	// Valid alert triggers once; duplicate eventID replays without starting a second run.
	if rec := post("runlore", api.CapabilityEventRequest{EventID: "e3", Task: "3buqdlot", BindingID: "prod-rds-health-v1", AlertName: "RDSHighConnections"}); rec.Code != http.StatusOK {
		t.Fatalf("valid event = %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("runlore", api.CapabilityEventRequest{EventID: "e3", Task: "3buqdlot", BindingID: "prod-rds-health-v1", AlertName: "RDSHighConnections"}); rec.Code != http.StatusOK {
		t.Fatalf("duplicate event = %d %s", rec.Code, rec.Body.String())
	}
	if len(coord.started) != 1 {
		t.Fatalf("expected 1 coordinator start across deduped events, got %v", coord.started)
	}
}
