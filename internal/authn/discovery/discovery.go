// SPDX-License-Identifier: Apache-2.0

// Package discovery reads an issuer's OpenID Provider Configuration (OIDC Discovery): the document,
// its issuer pinned byte for byte, its endpoints held to https. It is a leaf, free of Kubernetes, so a
// binary that only mints a client-credentials token (maku-slack) need not import authn's TokenReview.
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Smana/maku/internal/httpx"
)

// maxDiscoveryBytes bounds an issuer's discovery document; real ones are a few KiB.
const maxDiscoveryBytes = 256 << 10

// ErrIssuerMismatch is a discovery document whose issuer is not the configured one, byte for byte.
var ErrIssuerMismatch = errors.New("discovery: the document's issuer is not the configured one (OIDC Discovery §4.3)")

// Document is what Maku reads from an issuer's OpenID Provider Configuration.
type Document struct {
	Issuer                      string `json:"issuer"`
	JWKSURI                     string `json:"jwks_uri"`
	AuthorizationEndpoint       string `json:"authorization_endpoint,omitempty"`
	TokenEndpoint               string `json:"token_endpoint,omitempty"`
	DeviceAuthorizationEndpoint string `json:"device_authorization_endpoint,omitempty"`
}

// URL is issuer's OpenID Provider Configuration URL (OIDC Discovery §4): a trailing slash
// on the issuer is not doubled.
func URL(issuer string) string {
	return strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
}

// Discover fetches issuer's OpenID Provider Configuration through hc. The document's issuer must
// equal issuer exactly (OIDC Discovery §4.3), and its jwks_uri be an absolute https:// URL. An
// error names the HTTP status, never the body.
func Discover(ctx context.Context, hc *http.Client, issuer string) (Document, error) {
	if !HTTPSEndpoint(issuer) {
		return Document{}, errors.New("authn: discovery needs an https:// issuer")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, URL(issuer), nil)
	if err != nil {
		return Document{}, fmt.Errorf("discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return Document{}, fmt.Errorf("discovery fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Document{}, fmt.Errorf("discovery fetch: status %d", resp.StatusCode)
	}
	body, err := httpx.ReadBody(resp.Body, maxDiscoveryBytes)
	if err != nil {
		return Document{}, fmt.Errorf("discovery fetch: %w", err)
	}
	var d Document
	if err := json.Unmarshal(body, &d); err != nil {
		return Document{}, errors.New("discovery decode: not a JSON document")
	}
	if d.Issuer != issuer {
		return Document{}, ErrIssuerMismatch
	}
	if !HTTPSEndpoint(d.JWKSURI) {
		return Document{}, errors.New("discovery: jwks_uri is not an absolute https:// URL")
	}
	// A client sends a refresh token, a device code or a client secret to these: never in clear.
	for name, ep := range map[string]string{"token_endpoint": d.TokenEndpoint,
		"device_authorization_endpoint": d.DeviceAuthorizationEndpoint, "authorization_endpoint": d.AuthorizationEndpoint} {
		if ep != "" && !HTTPSEndpoint(ep) {
			return Document{}, fmt.Errorf("discovery: %s is not an absolute https:// URL", name)
		}
	}
	return d, nil
}

// HTTPSEndpoint reports whether raw is an absolute https:// URL with no userinfo: what a client
// checks again before it sends a credential to an endpoint it read or stored.
func HTTPSEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}
