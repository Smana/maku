// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"slices"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

func findHTTPSRule(ep *ateapiv1.EgressPolicy, host string) *ateapiv1.HttpsRule {
	for _, r := range ep.GetRules() {
		if h := r.GetHttps(); h != nil && slices.Contains(h.GetHostnames(), host) {
			return h
		}
	}
	return nil
}

func findHTTPRule(ep *ateapiv1.EgressPolicy, host string) *ateapiv1.HttpRule {
	for _, r := range ep.GetRules() {
		if h := r.GetHttp(); h != nil && slices.Contains(h.GetHostnames(), host) {
			return h
		}
	}
	return nil
}

func findPassthroughHosts(ep *ateapiv1.EgressPolicy) []string {
	var out []string
	for _, r := range ep.GetRules() {
		if tp := r.GetTlsPassthrough(); tp != nil {
			out = append(out, tp.GetHostnames()...)
		}
	}
	return out
}

func TestBuildEgressPolicy(t *testing.T) {
	cfg := substrateTestConfig(t)
	cfg.Broker.URL = "https://room-broker.maku.svc.cluster.local:8443"
	cfg.Tracing = Tracing{
		OTLPEndpoint: "http://collector.obs.svc.cluster.local:4318",
		Collector:    Collector{Namespace: "obs", Labels: map[string]string{"app": "collector"}},
	}
	cfg.ClusterTools = ClusterTools{
		URL:            "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp",
		AudiencePrefix: "agent-router",
		Roles:          []string{"triager"},
		Classes:        []string{"internal"},
		Gateway:        ClusterToolsGateway{Namespace: "agent-gateway", PodLabels: map[string]string{"app": "ar"}, Port: 8081},
		ReadOnlyTools:  []string{"k8s_get"},
	}

	t.Run("public checks run phase 1 install open vs phase 2 runtime", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.Model = "tier-standard"
			r.Spec.Loop.Checks = true
			r.Spec.Loop.Search = true
			r.Spec.Loop.JudgeModel = "tier-light"
			r.Spec.Egress.Profiles = []v1alpha1.AgentRunEgressProfile{"golang", "terraform"}
		})

		ep1, err := BuildEgressPolicy(cfg, r, "abcdefgh", true)
		if err != nil {
			t.Fatalf("phase 1: %v", err)
		}
		if ep1.Metadata.Atespace != "maku-public" || ep1.Metadata.Name != "default" {
			t.Fatalf("metadata = %+v", ep1.Metadata)
		}

		// Model gateway: public port 8080, deduplicated audiences [tier-standard, tier-light].
		gw := findHTTPRule(ep1, "model-gateway.maku.svc.cluster.local")
		if gw == nil || !slices.Equal(gw.Ports.Numbers, []int32{8080}) {
			t.Fatalf("gateway rule = %+v", gw)
		}
		auds := gw.Effects.ReplaceHeaders[0].ActorJwt.Audiences
		wantAuds := []string{"maku-gateway.public.tier-standard", "maku-gateway.public.tier-light"}
		if !slices.Equal(auds, wantAuds) {
			t.Fatalf("gateway audiences = %v, want %v", auds, wantAuds)
		}

		// Room tools: maku-broker:8090 with ["room-tools"].
		rt := findHTTPRule(ep1, "room-broker.maku.svc.cluster.local")
		if rt == nil || !slices.Equal(rt.Ports.Numbers, []int32{8090}) || !slices.Equal(rt.Effects.ReplaceHeaders[0].ActorJwt.Audiences, []string{"room-tools"}) {
			t.Fatalf("room-tools rule = %+v", rt)
		}

		// Zero broker :8443 egress.
		for _, rule := range ep1.Rules {
			for _, p := range rule.GetHttps().GetPorts().GetNumbers() {
				if p == 8443 {
					t.Fatal("broker :8443 must never appear in Actor EgressPolicy")
				}
			}
		}

		// GitHub git + API MITM with ExternalSecret URIs.
		gh := findHTTPSRule(ep1, "github.com")
		if gh == nil || gh.Effects.ReplaceHeaders[0].Prefix != "Basic " || gh.Effects.ReplaceHeaders[0].CredentialUri != "ate-secret://maku-github/abcdefgh/git-basic" {
			t.Fatalf("github.com rule = %+v", gh)
		}
		ghAPI := findHTTPSRule(ep1, ForgeAPIHost)
		if ghAPI == nil || ghAPI.Effects.ReplaceHeaders[0].Prefix != "Bearer " || ghAPI.Effects.ReplaceHeaders[0].CredentialUri != "ate-secret://maku-github/abcdefgh/bearer" {
			t.Fatalf("api.github.com rule = %+v", ghAPI)
		}

		// Phase 1 passthrough has golang + terraform (install) + defaultInstallHosts + sentinel.
		tp1 := findPassthroughHosts(ep1)
		for _, h := range []string{"proxy.golang.org", "releases.hashicorp.com", "release-assets.githubusercontent.com", wire.SubstrateSentinelHost} {
			if !slices.Contains(tp1, h) {
				t.Errorf("phase 1 passthrough missing %q: %v", h, tp1)
			}
		}

		// Phase 2 strips install hosts and sentinel, keeping runtime golang hosts.
		ep2, err := BuildEgressPolicy(cfg, r, "abcdefgh", false)
		if err != nil {
			t.Fatalf("phase 2: %v", err)
		}
		tp2 := findPassthroughHosts(ep2)
		if !slices.Contains(tp2, "proxy.golang.org") {
			t.Errorf("phase 2 missing runtime profile host proxy.golang.org: %v", tp2)
		}
		for _, h := range []string{"releases.hashicorp.com", "release-assets.githubusercontent.com", wire.SubstrateSentinelHost} {
			if slices.Contains(tp2, h) {
				t.Errorf("phase 2 leaked install host %q: %v", h, tp2)
			}
		}
	})

	t.Run("forge-api deny omits api.github.com and no roomRef omits room-tools", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.RoomRef = ""
			r.Annotations = map[string]string{runwatch.ForgeAPIAnnotation: runwatch.ForgeAPIDeny}
		})
		ep, err := BuildEgressPolicy(cfg, r, "abcdefgh", false)
		if err != nil {
			t.Fatal(err)
		}
		if findHTTPSRule(ep, ForgeAPIHost) != nil {
			t.Fatal("api.github.com must be omitted when forge-api=deny")
		}
		if findHTTPSRule(ep, "room-broker.maku.svc.cluster.local") != nil {
			t.Fatal("room-tools must be omitted when spec.roomRef is empty")
		}
	})

	t.Run("internal triager gets port 8081, cluster-tools, and zero public package registries", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.DataClass = "internal"
			r.Spec.Role = "triager"
			r.Spec.Model = "tier-standard"
			r.Spec.Egress.Profiles = []v1alpha1.AgentRunEgressProfile{"golang", "pypi"}
		})
		ep, err := BuildEgressPolicy(cfg, r, "abcdefgh", false)
		if err != nil {
			t.Fatal(err)
		}
		if ep.Metadata.Atespace != "maku-internal" {
			t.Fatalf("atespace = %q, want maku-internal", ep.Metadata.Atespace)
		}
		gw := findHTTPRule(ep, "model-gateway.maku.svc.cluster.local")
		if gw == nil || !slices.Equal(gw.Ports.Numbers, []int32{8081}) {
			t.Fatalf("internal gateway rule = %+v", gw)
		}
		ct := findHTTPRule(ep, "agent-router.agent-gateway.svc.cluster.local")
		if ct == nil || !slices.Equal(ct.Effects.ReplaceHeaders[0].ActorJwt.Audiences, []string{"agent-router.triager.internal"}) {
			t.Fatalf("cluster-tools rule = %+v", ct)
		}
		if tp := findPassthroughHosts(ep); len(tp) != 0 {
			t.Fatalf("internal run must have zero public package registries in tls_passthrough, got %v", tp)
		}
	})

	t.Run("sourceTag skips Phase 1 install hosts even when checks=true", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.Loop.Checks = true
			r.Spec.SourceTag = "tag-prev1234"
		})
		ep, err := BuildEgressPolicy(cfg, r, "abcdefgh", true)
		if err != nil {
			t.Fatal(err)
		}
		if tp := findPassthroughHosts(ep); slices.Contains(tp, wire.SubstrateSentinelHost) {
			t.Fatalf("sourceTag run must not open Phase 1 sentinel: %v", tp)
		}
	})
}
