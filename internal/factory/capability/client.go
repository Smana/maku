// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/httpx"
)

// Provider is the consumer interface Coordinator uses to execute, observe, and cancel operations
// on an isolated capability provider.
type Provider interface {
	Execute(ctx context.Context, d capwire.Dispatch) (capwire.Result, error)
	Observe(ctx context.Context, operationID string) (capwire.Result, error)
	Cancel(ctx context.Context, grantID string) error
}

// ErrRedirectRefused reports that a provider returned an HTTP redirect, which is never followed.
var ErrRedirectRefused = errors.New("capability provider redirects are refused")

// ErrPeerMismatch reports that the verified TLS peer certificate does not carry the configured peerIdentity.
var ErrPeerMismatch = errors.New("capability provider peer identity mismatch")

// Client speaks the mTLS provider contract against one configured provider origin.
type Client struct {
	origin       string
	peerIdentity string
	http         *http.Client
}

// ClientOptions configures one mTLS provider client.
type ClientOptions struct {
	Origin       string
	PeerIdentity string
	Roots        *x509.CertPool
	ClientCert   func(*tls.CertificateRequestInfo) (*tls.Certificate, error)
	Timeout      time.Duration
}

// NewClient builds a TLS 1.3 mTLS provider client that verifies the exact configured peerIdentity
// on every handshake and refuses redirects and oversized responses.
func NewClient(opts ClientOptions) (*Client, error) {
	u, err := url.Parse(opts.Origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" {
		return nil, fmt.Errorf("capability: invalid provider origin %q", opts.Origin)
	}
	if strings.TrimSpace(opts.PeerIdentity) == "" {
		return nil, errors.New("capability: peerIdentity is required")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	hc := httpx.New(timeout, opts.Roots)
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return ErrRedirectRefused
	}
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("capability: unexpected transport")
	}
	cloned := tr.Clone()
	if cloned.TLSClientConfig == nil {
		cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	} else {
		cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
	}
	cloned.TLSClientConfig.MinVersion = tls.VersionTLS13
	cloned.TLSClientConfig.RootCAs = opts.Roots
	if opts.ClientCert != nil {
		cloned.TLSClientConfig.GetClientCertificate = opts.ClientCert
	}
	wantPeer := opts.PeerIdentity
	cloned.TLSClientConfig.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return ErrPeerMismatch
		}
		if !CertMatchesPeer(cs.PeerCertificates[0], wantPeer) {
			return fmt.Errorf("%w: peer lacks %q", ErrPeerMismatch, wantPeer)
		}
		return nil
	}
	hc.Transport = cloned
	return &Client{
		origin:       strings.TrimRight(opts.Origin, "/"),
		peerIdentity: wantPeer,
		http:         hc,
	}, nil
}

// CertMatchesPeer reports whether cert carries want as an exact URI SAN, DNS SAN, or Subject CN.
func CertMatchesPeer(cert *x509.Certificate, want string) bool {
	if cert == nil || want == "" {
		return false
	}
	for _, u := range cert.URIs {
		if u.String() == want {
			return true
		}
	}
	if slices.Contains(cert.DNSNames, want) {
		return true
	}
	return cert.Subject.CommonName == want
}

// PeerIdentityFromRequest extracts the primary peer identity from a verified mTLS client cert
// (first URI SAN, else first DNS SAN, else Subject CommonName).
func PeerIdentityFromRequest(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	cert := r.TLS.PeerCertificates[0]
	if len(cert.URIs) > 0 {
		return cert.URIs[0].String()
	}
	if len(cert.DNSNames) > 0 {
		return cert.DNSNames[0]
	}
	return cert.Subject.CommonName
}

// Execute dispatches one bounded operation to POST /v1/operations.
func (c *Client) Execute(ctx context.Context, d capwire.Dispatch) (capwire.Result, error) {
	var out capwire.Result
	if err := c.doJSON(ctx, http.MethodPost, "/v1/operations", d, &out); err != nil {
		return capwire.Result{}, err
	}
	return out, nil
}

// Observe fetches the provider's recorded status for operationID from GET /v1/operations/{id}.
func (c *Client) Observe(ctx context.Context, operationID string) (capwire.Result, error) {
	var out capwire.Result
	if err := c.doJSON(ctx, http.MethodGet, "/v1/operations/"+url.PathEscape(operationID), nil, &out); err != nil {
		return capwire.Result{}, err
	}
	return out, nil
}

// Cancel marks grantID cancelled at the provider via POST /v1/grants/{grantID}/cancel.
func (c *Client) Cancel(ctx context.Context, grantID string) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/grants/"+url.PathEscape(grantID)+"/cancel", map[string]string{"grantID": grantID}, nil)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("capability client: marshal request: %w", err)
		}
		if len(raw) > capwire.MaxProviderBodyBytes {
			return errors.New("capability client: request exceeds 32 KiB")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, body)
	if err != nil {
		return fmt.Errorf("capability client: build request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, capwire.MaxProviderBodyBytes)
	if err != nil {
		return fmt.Errorf("capability client: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("capability client: provider returned HTTP %d", resp.StatusCode)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := decodeStrictJSON(raw, out); err != nil {
		return fmt.Errorf("capability client: decode response: %w", err)
	}
	return nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON")
	}
	return nil
}
