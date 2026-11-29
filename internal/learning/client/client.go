// SPDX-License-Identifier: Apache-2.0

// Package client is the audited HTTP/TLS client for maku-learning's internal API.
// Both maku-factory and maku-broker use it through consumer-side interfaces, never bypassing
// internal/httpx or reading static secrets at startup (tokens are read per request for rotation).
package client

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/learning/journey"
)

// MaxResponseBytes bounds every learning API response read into memory.
const MaxResponseBytes = 256 << 10

// Options configures a learning API Client.
type Options struct {
	BaseURL        string
	CAFile         string
	TokenFile      string
	Timeout        time.Duration
	AllowPlaintext bool // tests / local demo only
	HTTPClient     *http.Client
}

// Client talks to maku-learning's internal API over internal/httpx.
type Client struct {
	baseURL   string
	tokenFile string
	hc        *http.Client
}

// New constructs a validated Client. Refuses non-https BaseURL unless AllowPlaintext is set.
func New(opts Options) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(opts.BaseURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("learning client: invalid baseURL %q", opts.BaseURL)
	}
	if u.Scheme != "https" && (!opts.AllowPlaintext || u.Scheme != "http") {
		return nil, fmt.Errorf("learning client: baseURL %q must be https://", opts.BaseURL)
	}
	hc := opts.HTTPClient
	if hc == nil {
		var roots *x509.CertPool
		if opts.CAFile != "" {
			pem, err := os.ReadFile(opts.CAFile)
			if err != nil {
				return nil, fmt.Errorf("learning client: read CA file: %w", err)
			}
			roots = x509.NewCertPool()
			if !roots.AppendCertsFromPEM(pem) {
				return nil, errors.New("learning client: CA file contains no certificates")
			}
		}
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Second
		}
		hc = httpx.New(timeout, roots)
	}
	return &Client{
		baseURL:   strings.TrimRight(u.String(), "/"),
		tokenFile: opts.TokenFile,
		hc:        hc,
	}, nil
}

// SendEpisode implements journey.Sender by posting an id-only event to POST /v1/learning/episodes.
func (c *Client) SendEpisode(ctx context.Context, ev journey.Event) error {
	return c.postJSON(ctx, "/v1/learning/episodes", ev, nil)
}

// PostJSON sends a bounded authenticated JSON POST to path and decodes the response into out.
func (c *Client) PostJSON(ctx context.Context, path string, in, out any) error {
	return c.postJSON(ctx, path, in, out)
}

func (c *Client) postJSON(ctx context.Context, path string, in, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("learning client: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("learning client: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.tokenFile != "" {
		tokBytes, err := os.ReadFile(c.tokenFile)
		if err != nil {
			return fmt.Errorf("learning client: read token file: %w", err)
		}
		if tok := strings.TrimSpace(string(tokBytes)); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("learning client: %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := httpx.ReadBody(resp.Body, MaxResponseBytes)
	if err != nil {
		return fmt.Errorf("learning client: %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("learning client: %s: HTTP %d", path, resp.StatusCode)
	}
	if out != nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("learning client: decode %s: %w", path, err)
		}
	}
	return nil
}
