// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

const (
	// defaultActorJWTExpirationSeconds is the lifetime of Substrate-minted ActorJwt tokens
	// injected by atenet-egress (bounded [300, 3600] by ateapi.proto).
	defaultActorJWTExpirationSeconds = 600
	// egressPolicySingletonName is the required name of an Actor's singleton EgressPolicy.
	egressPolicySingletonName = "default"
)

// BuildEgressPolicy constructs the per-Actor Substrate EgressPolicy for run.
// Narrow HTTPS MITM is used strictly for credential-injected endpoints (model gateway,
// room-tools, cluster-tools, github.com, and api.github.com when not denied); package registries
// and Phase-1 install hosts use tls_passthrough on public runs only. maku-broker:8443 is never
// opened to Actors.
func BuildEgressPolicy(cfg Config, run *v1alpha1.AgentRun, runID string, installOpen bool) (*ateapiv1.EgressPolicy, error) {
	atCfg, ok := cfg.Substrate.AtespaceFor(class(run))
	if !ok {
		return nil, fmt.Errorf("substrate egress: unsupported dataClass %q", run.Spec.DataClass)
	}
	if runID == "" {
		return nil, fmt.Errorf("substrate egress: runID is required")
	}

	var rules []*ateapiv1.EgressRule

	// 1. Model gateway (narrow HTTP/HTTPS MITM with 1..3 exact alias audiences).
	m := cfg.GatewayModel(run)
	gwAudiences := []string{cfg.audience(run, m.Name)}
	if m.Judge != "" {
		gwAudiences = addUnique(gwAudiences, cfg.audience(run, m.Judge))
	}
	if m.Light != "" {
		gwAudiences = addUnique(gwAudiences, cfg.audience(run, m.Light))
	}
	gwScheme := "https"
	if u, err := url.Parse(cfg.Model.Gateway.URL); err == nil && u.Scheme != "" {
		gwScheme = u.Scheme
	}
	rules = append(rules, httpOrHTTPSRule(gwScheme, m.Host, safePort32(m.Port), &ateapiv1.HttpRuleEffects{
		ReplaceHeaders: []*ateapiv1.CredentialHeader{
			{
				Header: "Authorization",
				Prefix: "Bearer ",
				ActorJwt: &ateapiv1.ActorJwtSource{
					Audiences:         gwAudiences,
					ExpirationSeconds: defaultActorJWTExpirationSeconds,
				},
			},
		},
	}))

	// 2. Room tools (maku-broker:8090) when the run belongs to a Room.
	if run.Spec.RoomRef != "" && cfg.RoomToolsURL != "" {
		u, err := url.Parse(cfg.RoomToolsURL)
		if err != nil || u.Hostname() == "" {
			return nil, fmt.Errorf("substrate egress: invalid roomToolsURL %q", cfg.RoomToolsURL)
		}
		port := cfg.roomToolsPort()
		rules = append(rules, httpOrHTTPSRule(u.Scheme, u.Hostname(), safePort32(port), &ateapiv1.HttpRuleEffects{
			ReplaceHeaders: []*ateapiv1.CredentialHeader{
				{
					Header: "Authorization",
					Prefix: "Bearer ",
					ActorJwt: &ateapiv1.ActorJwtSource{
						Audiences:         []string{"room-tools"},
						ExpirationSeconds: defaultActorJWTExpirationSeconds,
					},
				},
			},
		}))
	}

	// 3. Cluster tools (opt-in second MCP server for matching role + dataClass + room).
	if cfg.ClusterToolsFor(run) {
		var ctPort int32
		ctScheme := "https"
		if u, err := url.Parse(cfg.ClusterTools.URL); err == nil {
			if u.Scheme != "" {
				ctScheme = u.Scheme
			}
			if p, err := strconv.ParseInt(u.Port(), 10, 32); err == nil && p > 0 && p <= 65535 {
				ctPort = int32(p)
			}
		}
		if cfg.ClusterTools.Gateway.Port > 0 {
			ctPort = safePort32(cfg.ClusterTools.Gateway.Port)
		}
		rules = append(rules, httpOrHTTPSRule(ctScheme, cfg.ClusterTools.host(), ctPort, &ateapiv1.HttpRuleEffects{
			ReplaceHeaders: []*ateapiv1.CredentialHeader{
				{
					Header: "Authorization",
					Prefix: "Bearer ",
					ActorJwt: &ateapiv1.ActorJwtSource{
						Audiences:         []string{cfg.clusterAudience(run)},
						ExpirationSeconds: defaultActorJWTExpirationSeconds,
					},
				},
			},
		}))
	}

	// 4. GitHub git over HTTPS MITM with ExternalSecret git-basic credential.
	provider := cfg.Substrate.EffectiveCredentialProviderName()
	rules = append(rules, &ateapiv1.EgressRule{
		Https: &ateapiv1.HttpsRule{
			Hostnames: []string{"github.com"},
			Ports:     &ateapiv1.Ports{Numbers: []int32{443}},
			Effects: &ateapiv1.HttpRuleEffects{
				ReplaceHeaders: []*ateapiv1.CredentialHeader{
					{
						Header:        "Authorization",
						Prefix:        "Basic ",
						CredentialUri: fmt.Sprintf("ate-secret://%s/%s/git-basic", provider, runID),
					},
				},
			},
		},
	})

	// 5. GitHub API over HTTPS MITM with ExternalSecret bearer credential — omitted when denied.
	if !forgeAPIDenied(run) {
		rules = append(rules, &ateapiv1.EgressRule{
			Https: &ateapiv1.HttpsRule{
				Hostnames: []string{ForgeAPIHost},
				Ports:     &ateapiv1.Ports{Numbers: []int32{443}},
				Effects: &ateapiv1.HttpRuleEffects{
					ReplaceHeaders: []*ateapiv1.CredentialHeader{
						{
							Header:        "Authorization",
							Prefix:        "Bearer ",
							CredentialUri: fmt.Sprintf("ate-secret://%s/%s/bearer", provider, runID),
						},
					},
				},
			},
		})
	}

	// 6. Optional OTLP collector (no credential injection).
	if cfg.Tracing.enabled() {
		u, _ := url.Parse(cfg.Tracing.OTLPEndpoint)
		port := safePort32(cfg.Tracing.port())
		if u != nil && u.Scheme == "https" {
			rules = append(rules, &ateapiv1.EgressRule{
				Https: &ateapiv1.HttpsRule{
					Hostnames: []string{cfg.Tracing.host()},
					Ports:     &ateapiv1.Ports{Numbers: []int32{port}},
				},
			})
		} else {
			rules = append(rules, &ateapiv1.EgressRule{
				Http: &ateapiv1.HttpRule{
					Hostnames: []string{cfg.Tracing.host()},
					Ports:     &ateapiv1.Ports{Numbers: []int32{port}},
				},
			})
		}
	}

	// 7. Package registries (tls_passthrough, public dataClass ONLY) and Phase-1 install window.
	var passthrough []string
	addPassthrough := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" || h == "github.com" || h == ForgeAPIHost {
			return
		}
		passthrough = addUnique(passthrough, h)
	}

	if class(run) == "public" {
		for _, p := range run.Spec.Egress.Profiles {
			ep, ok := cfg.EgressProfiles[string(p)]
			if !ok || ep.EffectiveKind() != EgressProfileRun {
				continue
			}
			for _, h := range ep.Hosts {
				addPassthrough(h)
			}
		}
	}

	if installOpen && run.Spec.Loop.Checks && run.Spec.SourceTag == "" {
		if class(run) == "public" {
			for _, h := range substrateInstallHosts(cfg, run) {
				addPassthrough(h)
			}
		}
		addPassthrough(wire.SubstrateSentinelHost)
	}

	if len(passthrough) > 0 {
		slices.Sort(passthrough)
		rules = append(rules, &ateapiv1.EgressRule{
			TlsPassthrough: &ateapiv1.TlsPassthroughRule{
				Hostnames: passthrough,
				Ports:     &ateapiv1.Ports{Numbers: []int32{443}},
			},
		})
	}

	return &ateapiv1.EgressPolicy{
		Metadata: &ateapiv1.ResourceMetadata{
			Atespace: atCfg.Name,
			Name:     egressPolicySingletonName,
		},
		Rules: rules,
	}, nil
}

// substrateInstallHosts returns all Phase-1 install hosts for a checks-enabled public run,
// including install-kind profiles (Substrate narrows egress via UpdateActorEgressPolicy).
func substrateInstallHosts(cfg Config, run *v1alpha1.AgentRun) []string {
	var out []string
	for _, h := range cfg.InstallEgress.Hosts {
		out = addUnique(out, h)
	}
	for _, p := range cfg.InstallEgress.HookProfiles {
		for _, h := range cfg.EgressProfiles[p].Hosts {
			out = addUnique(out, h)
		}
	}
	for _, p := range run.Spec.Egress.Profiles {
		for _, h := range installProfileHosts[string(p)] {
			out = addUnique(out, h)
		}
		if ep, ok := cfg.EgressProfiles[string(p)]; ok && ep.EffectiveKind() == EgressProfileInstall {
			for _, h := range ep.Hosts {
				out = addUnique(out, h)
			}
		}
	}
	return out
}

// httpOrHTTPSRule emits an HttpRule when scheme is "http" and an HttpsRule otherwise.
func httpOrHTTPSRule(scheme, host string, port int32, effects *ateapiv1.HttpRuleEffects) *ateapiv1.EgressRule {
	if strings.EqualFold(scheme, "http") {
		return &ateapiv1.EgressRule{
			Http: &ateapiv1.HttpRule{
				Hostnames: []string{host},
				Ports:     &ateapiv1.Ports{Numbers: []int32{port}},
				Effects:   effects,
			},
		}
	}
	return &ateapiv1.EgressRule{
		Https: &ateapiv1.HttpsRule{
			Hostnames: []string{host},
			Ports:     &ateapiv1.Ports{Numbers: []int32{port}},
			Effects:   effects,
		},
	}
}

// safePort32 clamps a TCP port into [0, 65535] before int32 conversion (gosec G115).
func safePort32(p int) int32 {
	if p < 0 || p > 65535 {
		return 0
	}
	return int32(p)
}
