// SPDX-License-Identifier: Apache-2.0

package app

import (
	"os"
	"path/filepath"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"github.com/Smana/maku/internal/bridge"
	"github.com/Smana/maku/internal/runwatch"
)

func TestBridgeExternalConfigValidation(t *testing.T) {
	write := func(t *testing.T, body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	validYAML := `
broker:
  url: https://maku-broker.agent-system.svc:8443
  tokenFile: /var/run/secrets/maku-bridge/token
substrate:
  routerURL: https://atenet-router.ate-system.svc:8444
  caFile: /etc/substrate-ca/ca.crt
  clientCertFile: /var/run/secrets/substrate-client/tls.crt
runs:
  namespace: agents
`
	cfg, err := LoadExternalBridgeConfig(write(t, validYAML))
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfg.MaxRuns != bridge.DefaultMaxRuns || cfg.OpsAddr != ":9090" || cfg.Runs.NamePrefix != "run-" {
		t.Fatalf("defaults not applied: %+v", cfg)
	}

	cases := []struct {
		name string
		yaml string
	}{
		{"unknown field rejected", validYAML + "bogusField: 123\n"},
		{"plain http broker rejected", `
broker:
  url: http://maku-broker:8443
  tokenFile: /tmp/tok
substrate:
  routerURL: https://atenet-router:8444
  caFile: /tmp/ca
  clientCertFile: /tmp/cert
runs:
  namespace: agents
`},
		{"missing routerURL rejected", `
broker:
  url: https://maku-broker:8443
  tokenFile: /tmp/tok
substrate:
  caFile: /tmp/ca
  clientCertFile: /tmp/cert
runs:
  namespace: agents
`},
		{"missing runs.namespace rejected", `
broker:
  url: https://maku-broker:8443
  tokenFile: /tmp/tok
substrate:
  routerURL: https://atenet-router:8444
  caFile: /tmp/ca
  clientCertFile: /tmp/cert
`},
		{"negative maxRuns rejected", validYAML + "maxRuns: -1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadExternalBridgeConfig(write(t, tc.yaml)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestBridgeLiveActorFromUnstructured(t *testing.T) {
	u := &unstructured.Unstructured{
		Object: map[string]any{
			"metadata": map[string]any{
				"name":      "run-abcdefgh",
				"namespace": "agents",
				"uid":       "11111111-2222-3333-4444-555555555555",
				"annotations": map[string]any{
					runwatch.OperatingModeAnnotation: bridge.OperatingModeSuspended,
				},
			},
			"spec": map[string]any{
				"roomRef":     "rm-42",
				"harness":     "opencode",
				"branch":      "feat/x",
				"dataClass":   "public",
				"suspendable": true,
				"egress":      map[string]any{"profiles": []any{"go", "npm"}},
				"loop":        map[string]any{"search": true},
				"screenshots": map[string]any{"enabled": true},
			},
			"status": map[string]any{
				"phase":    "Running",
				"actorUID": "actor-uid-99",
				"atespace": "maku-public",
			},
		},
	}
	u.SetUID(types.UID("11111111-2222-3333-4444-555555555555"))

	got, ok := liveActorFromUnstructured(u, "run-")
	if !ok {
		t.Fatal("expected live actor to be accepted")
	}
	if got.RunID != "abcdefgh" || got.RoomID != "rm-42" || got.ActorUID != "actor-uid-99" ||
		got.Atespace != "maku-public" || got.Harness != "opencode" ||
		got.ConversationID != "11111111-2222-3333-4444-555555555555" ||
		got.OperatingMode != bridge.OperatingModeSuspended || !got.Screenshots || !got.SearchBuiltin || !got.Suspendable {
		t.Fatalf("unexpected LiveActor: %+v", got)
	}

	// Terminal phase is excluded.
	_ = unstructured.SetNestedField(u.Object, "Succeeded", "status", "phase")
	if _, ok := liveActorFromUnstructured(u, "run-"); ok {
		t.Fatal("terminal run should not be live")
	}
}
