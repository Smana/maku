// SPDX-License-Identifier: Apache-2.0

package config

import "strings"

const (
	defaultCredProviderName     = "maku-github"           //nolint:gosec // provider identifier, not a credential
	defaultCredActorTrustDomain = "substrate-actor.local" //nolint:gosec // SPIFFE trust domain, not a credential
)

// CredProvider configures maku-factory's embedded Agent Substrate mTLS gRPC
// CredentialProvider listener (:8083). Leaving Listen empty disables it.
type CredProvider struct {
	Listen           string    `json:"listen,omitempty"`
	TLS              ServerTLS `json:"tls,omitzero"`
	ClientCAFile     string    `json:"clientCAFile,omitempty"`
	AllowedSPIFFEIDs []string  `json:"allowedSPIFFEIDs,omitempty"`
	ProviderName     string    `json:"providerName,omitempty"`
	ActorTrustDomain string    `json:"actorTrustDomain,omitempty"`
}

// ApplyDefaults fills ProviderName and ActorTrustDomain when Listen is set.
func (c *CredProvider) ApplyDefaults() {
	if c.Listen == "" {
		return
	}
	if c.ProviderName == "" {
		c.ProviderName = defaultCredProviderName
	}
	if c.ActorTrustDomain == "" {
		c.ActorTrustDomain = defaultCredActorTrustDomain
	}
}

func (c *CredProvider) validate(bad func(string, ...any)) {
	if c.Listen == "" {
		return
	}
	if c.TLS.CertFile == "" || c.TLS.KeyFile == "" {
		bad("credProvider.tls needs certFile and keyFile when credProvider.listen is set")
	}
	if c.ClientCAFile == "" {
		bad("credProvider.clientCAFile is required when credProvider.listen is set")
	}
	if len(c.AllowedSPIFFEIDs) == 0 {
		bad("credProvider.allowedSPIFFEIDs must not be empty when credProvider.listen is set")
	}
	for _, id := range c.AllowedSPIFFEIDs {
		if !strings.HasPrefix(id, "spiffe://") || len(id) <= len("spiffe://") {
			bad("credProvider.allowedSPIFFEIDs %q must start with spiffe://", id)
		}
	}
	if strings.Contains(c.ProviderName, "/") {
		bad("credProvider.providerName %q must not contain '/'", c.ProviderName)
	}
	if strings.Contains(c.ActorTrustDomain, "/") {
		bad("credProvider.actorTrustDomain %q must not contain '/'", c.ActorTrustDomain)
	}
}
