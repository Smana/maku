// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const goodSubstrateConfig = `
namespace: agents
namePrefix: run-
runtimeMode: substrate
model:
  mode: gateway
  gateway:
    url: http://model-gateway.maku.svc.cluster.local
    aliases:
      public: [agent-default, tier-light, tier-standard]
      internal: [tier-light, tier-standard]
roomToolsURL: http://room-broker.maku.svc.cluster.local:8090/mcp
images:
  harness: ghcr.io/smana/maku-harness@sha256:1111111111111111111111111111111111111111111111111111111111111111
  opencode: ghcr.io/smana/maku-opencode@sha256:2222222222222222222222222222222222222222222222222222222222222222
  browser: ghcr.io/smana/maku-browser@sha256:3333333333333333333333333333333333333333333333333333333333333333
  postgres: docker.io/library/postgres@sha256:4444444444444444444444444444444444444444444444444444444444444444
  redis: docker.io/library/redis@sha256:5555555555555555555555555555555555555555555555555555555555555555
substrate:
  apiEndpoint: dns:///api.ate-system.svc.cluster.local:443
  routerURL: https://atenet-router.ate-system.svc.cluster.local:8444
  idpIssuer: https://idp.ate-system.svc.cluster.local
  caFile: /var/run/substrate/ca.crt
  clientCertFile: /var/run/substrate/client.pem
  storageBackend: gcs
  maxConcurrentActors: 10
  atespaces:
    public:
      workerSelector:
        maku.ogenki.io/pool: public-gvisor
    internal:
      workerSelector:
        maku.ogenki.io/pool: internal-microvm
`

func substrateTestConfig(t *testing.T) Config {
	t.Helper()
	c, err := cfgFrom(t, goodSubstrateConfig)
	if err != nil {
		t.Fatalf("substrateTestConfig: %v", err)
	}
	return c
}

func TestSubstrateConfigDefaults(t *testing.T) {
	c := substrateTestConfig(t)
	if c.EffectiveRuntimeMode() != RuntimeModeSubstrate {
		t.Fatalf("EffectiveRuntimeMode = %q, want %q", c.EffectiveRuntimeMode(), RuntimeModeSubstrate)
	}
	if c.Substrate.Atespaces.Public.Name != "maku-public" {
		t.Errorf("public atespace = %q, want maku-public", c.Substrate.Atespaces.Public.Name)
	}
	if c.Substrate.Atespaces.Internal.Name != "maku-internal" {
		t.Errorf("internal atespace = %q, want maku-internal", c.Substrate.Atespaces.Internal.Name)
	}
	if c.Substrate.Atespaces.Public.IsRequireMicroVM() {
		t.Errorf("public requireMicroVM should default to false")
	}
	if !c.Substrate.Atespaces.Internal.IsRequireMicroVM() {
		t.Errorf("internal requireMicroVM should default to true")
	}
	if c.Substrate.ParsedTagTTL() != DefaultTagTTL {
		t.Errorf("tagTTL = %s, want %s", c.Substrate.ParsedTagTTL(), DefaultTagTTL)
	}
	if c.Substrate.EffectiveCredentialProviderName() != DefaultCredentialProviderName {
		t.Errorf("cred provider = %q, want %q", c.Substrate.EffectiveCredentialProviderName(), DefaultCredentialProviderName)
	}
	if ws := c.Warnings(); len(ws) != 0 {
		t.Errorf("unexpected warnings on gcs + requireMicroVM=true: %v", ws)
	}
}

func TestSubstrateConfigPodModeUntouched(t *testing.T) {
	c := testConfig(t)
	if c.EffectiveRuntimeMode() != RuntimeModePod {
		t.Fatalf("default EffectiveRuntimeMode = %q, want %q", c.EffectiveRuntimeMode(), RuntimeModePod)
	}
	c2, err := cfgFrom(t, goodConfig+"runtimeMode: pod\n")
	if err != nil {
		t.Fatalf("explicit pod mode: %v", err)
	}
	if c2.EffectiveRuntimeMode() != RuntimeModePod {
		t.Fatalf("explicit pod EffectiveRuntimeMode = %q", c2.EffectiveRuntimeMode())
	}
	if _, err := cfgFrom(t, goodConfig+"substrate:\n  apiEndpoint: foo:443\n"); err == nil {
		t.Fatal("expected error when substrate block is set under runtimeMode pod")
	}
}

func TestSubstrateConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "unknown runtimeMode",
			body: strings.Replace(goodSubstrateConfig, "runtimeMode: substrate", "runtimeMode: nomad", 1),
			want: "runtimeMode",
		},
		{
			name: "allowUnsandboxed refused in substrate mode",
			body: goodSubstrateConfig + "allowUnsandboxed: true\n",
			want: "allowUnsandboxed",
		},
		{
			name: "model mode secret refused in substrate mode",
			body: strings.Replace(goodSubstrateConfig, "mode: gateway", "mode: secret", 1),
			want: "model.mode gateway",
		},
		{
			name: "missing apiEndpoint",
			body: strings.Replace(goodSubstrateConfig, "  apiEndpoint: dns:///api.ate-system.svc.cluster.local:443\n", "", 1),
			want: "substrate.apiEndpoint",
		},
		{
			name: "non-https routerURL",
			body: strings.Replace(goodSubstrateConfig, "https://atenet-router", "http://atenet-router", 1),
			want: "substrate.routerURL",
		},
		{
			name: "non-https idpIssuer",
			body: strings.Replace(goodSubstrateConfig, "https://idp.ate-system", "http://idp.ate-system", 1),
			want: "substrate.idpIssuer",
		},
		{
			name: "missing caFile",
			body: strings.Replace(goodSubstrateConfig, "  caFile: /var/run/substrate/ca.crt\n", "", 1),
			want: "substrate.caFile",
		},
		{
			name: "missing clientCertFile",
			body: strings.Replace(goodSubstrateConfig, "  clientCertFile: /var/run/substrate/client.pem\n", "", 1),
			want: "substrate.clientCertFile",
		},
		{
			name: "identical public and internal atespaces",
			body: strings.Replace(goodSubstrateConfig, "    public:\n", "    public:\n      name: shared\n", 1) + "",
			want: "",
		},
		{
			name: "missing public workerSelector",
			body: strings.Replace(goodSubstrateConfig, "      workerSelector:\n        maku.ogenki.io/pool: public-gvisor\n", "", 1),
			want: "public.workerSelector",
		},
		{
			name: "missing internal workerSelector",
			body: strings.Replace(goodSubstrateConfig, "      workerSelector:\n        maku.ogenki.io/pool: internal-microvm\n", "", 1),
			want: "internal.workerSelector",
		},
		{
			name: "zero maxConcurrentActors",
			body: strings.Replace(goodSubstrateConfig, "maxConcurrentActors: 10", "maxConcurrentActors: 0", 1),
			want: "maxConcurrentActors",
		},
		{
			name: "invalid storageBackend",
			body: strings.Replace(goodSubstrateConfig, "storageBackend: gcs", "storageBackend: local", 1),
			want: "storageBackend",
		},
		{
			name: "tagTTL below lower bound",
			body: goodSubstrateConfig + "  tagTTL: 30m\n",
			want: "tagTTL",
		},
		{
			name: "tagTTL above upper bound",
			body: goodSubstrateConfig + "  tagTTL: 1000h\n",
			want: "tagTTL",
		},
		{
			name: "tagTTL unparseable",
			body: goodSubstrateConfig + "  tagTTL: forever\n",
			want: "tagTTL",
		},
	}
	// Fix identical atespace case cleanly.
	cases[8].body = strings.Replace(
		strings.Replace(goodSubstrateConfig, "    public:\n", "    public:\n      name: same-ate\n", 1),
		"    internal:\n", "    internal:\n      name: same-ate\n", 1,
	)
	cases[8].want = "must differ"

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfgFrom(t, tc.body)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestSubstrateConfigWarningsAndStorageBackends(t *testing.T) {
	for _, backend := range []string{StorageBackendS3, StorageBackendRustFS} {
		t.Run("storage_"+backend, func(t *testing.T) {
			body := strings.Replace(goodSubstrateConfig, "storageBackend: gcs", "storageBackend: "+backend, 1)
			c, err := cfgFrom(t, body)
			if err != nil {
				t.Fatalf("backend %s: %v", backend, err)
			}
			if !c.Substrate.S3SharedSnapshotRole() {
				t.Fatalf("S3SharedSnapshotRole = false for %s", backend)
			}
			ws := c.Warnings()
			if !slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(w, UnsafeSubstrateS3SharedSnapshotRole) }) {
				t.Fatalf("expected %s warning, got %v", UnsafeSubstrateS3SharedSnapshotRole, ws)
			}
		})
	}

	t.Run("internal requireMicroVM false opt-out warns", func(t *testing.T) {
		body := strings.Replace(goodSubstrateConfig, "    internal:\n", "    internal:\n      requireMicroVM: false\n", 1)
		c, err := cfgFrom(t, body)
		if err != nil {
			t.Fatalf("opt-out requireMicroVM=false should be valid: %v", err)
		}
		if c.Substrate.Atespaces.Internal.IsRequireMicroVM() {
			t.Fatal("expected IsRequireMicroVM() == false")
		}
		ws := c.Warnings()
		if !slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(w, "requireMicroVM") }) {
			t.Fatalf("expected requireMicroVM warning, got %v", ws)
		}
	})

	t.Run("custom valid tagTTL", func(t *testing.T) {
		body := goodSubstrateConfig + "  tagTTL: 24h\n"
		c, err := cfgFrom(t, body)
		if err != nil {
			t.Fatalf("24h tagTTL: %v", err)
		}
		if c.Substrate.ParsedTagTTL() != 24*time.Hour {
			t.Fatalf("ParsedTagTTL = %s, want 24h", c.Substrate.ParsedTagTTL())
		}
	})
}
