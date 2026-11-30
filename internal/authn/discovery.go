// SPDX-License-Identifier: Apache-2.0

package authn

import (
	"context"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn/discovery"
)

// ErrIssuerMismatch is a discovery document whose issuer is not the configured one, byte for byte.
var ErrIssuerMismatch = discovery.ErrIssuerMismatch

// Discovery is what Maku reads from an issuer's OpenID Provider Configuration (discovery.Document).
type Discovery = discovery.Document

// DiscoveryURL is issuer's OpenID Provider Configuration URL (discovery.URL).
func DiscoveryURL(issuer string) string { return discovery.URL(issuer) }

// Discover fetches issuer's OpenID Provider Configuration through hc (discovery.Discover).
func Discover(ctx context.Context, hc *http.Client, issuer string) (Discovery, error) {
	return discovery.Discover(ctx, hc, issuer)
}

// HTTPSEndpoint reports whether raw is an absolute https:// URL with no userinfo (discovery.HTTPSEndpoint).
func HTTPSEndpoint(raw string) bool { return discovery.HTTPSEndpoint(raw) }

func httpsURL(raw string) bool { return discovery.HTTPSEndpoint(raw) }

// NewDiscoveringVerifier is NewLazyVerifier with the JWKS URL read from the issuer's discovery
// document, at each fetch: nothing is fetched at construction, so an IdP that is down does not
// stop the process, and until it answers every token is refused.
func NewDiscoveringVerifier(issuer string, opts ...Option) (*Verifier, error) {
	if !httpsURL(issuer) {
		return nil, errors.New("authn: discovery needs an https:// issuer")
	}
	v, err := NewLazyVerifier(issuer, DiscoveryURL(issuer), opts...)
	if err != nil {
		return nil, err
	}
	c := v.jwks
	c.discover = func(ctx context.Context) (string, error) {
		d, err := Discover(ctx, c.client, issuer)
		if err != nil {
			return "", err
		}
		return d.JWKSURI, nil
	}
	return v, nil
}
