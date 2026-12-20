// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestCredProviderConfig(t *testing.T) {
	t.Run("empty block is valid and disabled", func(t *testing.T) {
		cfg, err := Parse([]byte(good))
		if err != nil {
			t.Fatalf("Parse(good) err = %v", err)
		}
		if cfg.CredProvider.Listen != "" {
			t.Fatalf("Listen = %q, want empty", cfg.CredProvider.Listen)
		}
	})

	t.Run("valid block applies defaults", func(t *testing.T) {
		raw := good + `
credProvider:
  listen: ":8083"
  tls:
    certFile: /etc/maku-factory-cred-tls/tls.crt
    keyFile: /etc/maku-factory-cred-tls/tls.key
  clientCAFile: /etc/substrate-ca/ca.crt
  allowedSPIFFEIDs:
    - spiffe://cluster.local/ns/ate-system/sa/atenet-egress
`
		cfg, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("Parse err = %v", err)
		}
		if cfg.CredProvider.ProviderName != "maku-github" {
			t.Fatalf("ProviderName = %q, want maku-github", cfg.CredProvider.ProviderName)
		}
		if cfg.CredProvider.ActorTrustDomain != "substrate-actor.local" {
			t.Fatalf("ActorTrustDomain = %q, want substrate-actor.local", cfg.CredProvider.ActorTrustDomain)
		}
	})

	cases := []struct {
		name    string
		block   string
		wantSub string
	}{
		{
			name: "missing tls files",
			block: `
credProvider:
  listen: ":8083"
  clientCAFile: /etc/substrate-ca/ca.crt
  allowedSPIFFEIDs: [spiffe://cluster.local/ns/ate-system/sa/atenet-egress]
`,
			wantSub: "credProvider.tls",
		},
		{
			name: "missing clientCAFile",
			block: `
credProvider:
  listen: ":8083"
  tls: {certFile: /a/tls.crt, keyFile: /a/tls.key}
  allowedSPIFFEIDs: [spiffe://cluster.local/ns/ate-system/sa/atenet-egress]
`,
			wantSub: "credProvider.clientCAFile",
		},
		{
			name: "missing allowedSPIFFEIDs",
			block: `
credProvider:
  listen: ":8083"
  tls: {certFile: /a/tls.crt, keyFile: /a/tls.key}
  clientCAFile: /etc/substrate-ca/ca.crt
`,
			wantSub: "credProvider.allowedSPIFFEIDs",
		},
		{
			name: "non-spiffe allowedSPIFFEIDs entry",
			block: `
credProvider:
  listen: ":8083"
  tls: {certFile: /a/tls.crt, keyFile: /a/tls.key}
  clientCAFile: /etc/substrate-ca/ca.crt
  allowedSPIFFEIDs: [https://not-a-spiffe-id]
`,
			wantSub: "must start with spiffe://",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(good + tc.block))
			if err == nil {
				t.Fatalf("Parse succeeded, want error containing %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("Parse error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}
