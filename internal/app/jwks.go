// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/metrics"
)

const (
	// jwksRefreshEvery keeps held keys and the LastRefresh gauge fresh on an idle
	// broker (Ruling AQ): the cache otherwise refetches only when a token arrives.
	jwksRefreshEvery = time.Hour
	// jwksJitter spreads the replicas' refreshes over a tenth of the period.
	jwksJitter = jwksRefreshEvery / 10
	// jwksRefreshTimeout bounds one refresh, a wait for one in flight included.
	jwksRefreshTimeout = 30 * time.Second
	// jwksClientTimeout bounds an HTTP fetch for a custom-CA JWKS endpoint.
	jwksClientTimeout = 10 * time.Second
)

// newVerifier builds one issuer's verifier. An eager one fetches the JWKS now; a
// lazy one on its first token or refresh.
type newVerifier func(ctx context.Context, issuer, jwksURL string, lazy bool) (*authn.Verifier, error)

// jwksVerifier is the broker's newVerifier: a JWKS fetched through httpx, its
// refreshes logged. An empty JWKS URL reads it from the issuer's discovery document, lazily
// whatever lazy says (only the humans' issuer may omit it). opts are for tests.
func jwksVerifier(log *slog.Logger, opts ...authn.Option) newVerifier {
	opts = append([]authn.Option{authn.WithLogger(log)}, opts...)
	return func(ctx context.Context, issuer, jwksURL string, lazy bool) (*authn.Verifier, error) {
		switch {
		case jwksURL == "":
			return authn.NewDiscoveringVerifier(issuer, opts...)
		case lazy:
			return authn.NewLazyVerifier(issuer, jwksURL, opts...)
		}
		return authn.NewVerifier(ctx, issuer, jwksURL, opts...)
	}
}

// auth is every caller kind's authenticator, and the distinct verifiers behind
// them for refreshJWKS.
type auth struct {
	runs      *authn.Runs
	bridges   *authn.Systems // nil while bridgePrincipals is empty
	systems   *authn.Systems
	humans    humanapi.Authenticator // *authn.Humans, or *authn.Local in local mode
	sponsored *authn.Sponsored       // nil while human.mcp.sponsored is empty
	verifiers []*authn.Verifier
	// roomTokens and roomPatterns are :8090's own check in roomTools.auth tokenreview or jwks:
	// the verifier for the room tools audience, and the matching run issuers' subject patterns.
	// Nil in key mode.
	roomTokens   authn.RunVerifier
	roomPatterns []*regexp.Regexp
}

// multiRunVerifier tries each RunVerifier in order, advancing only on authn.ErrWrongIssuer,
// so :8090 in roomTools.auth jwks can verify tokens across multiple jwks-mode runIssuers.
type multiRunVerifier []authn.RunVerifier

func (ms multiRunVerifier) Verify(ctx context.Context, raw, audience string) (*authn.Claims, error) {
	for _, v := range ms {
		c, err := v.Verify(ctx, raw, audience)
		if errors.Is(err, authn.ErrWrongIssuer) {
			continue
		}
		return c, err
	}
	return nil, fmt.Errorf("%w: no allowlisted issuer", authn.ErrWrongIssuer)
}

func loadCertPool(path string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read issuer CA file %q: %w", path, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("issuer CA file %q contains no valid PEM certificates", path)
	}
	return pool, nil
}

// authenticators builds the run, system and human verifiers. The machine ones
// fetch their JWKS now, so an unreachable cluster issuer fails the rollout. The
// human one is lazy: the IdP being down must not fail the rollout, nor :8443
// with it (FORWARD 2.6); until it answers, humans are refused. One verifier
// serves each (issuer, JWKS URL): the cluster's issuer usually signs both kinds
// of machine token, and one cache then refreshes once. reviews supplies the
// apiserver client a tokenreview issuer asks for, and is called at most once,
// only when one is configured. Every distinct JWKS verifier, the human one
// included, is refreshed and gauged (Ruling AQ); a TokenReview verifier is not
// one, and adds no series of its own.
func authenticators(ctx context.Context, cfg config.Config, m *metrics.Set, build newVerifier, reviews tokenReviewClient) (auth, error) {
	byKey := map[[3]string]*authn.Verifier{}
	var all []*authn.Verifier
	verifier := func(issuer, jwksURL, caFile string, lazy bool) (*authn.Verifier, error) {
		key := [3]string{issuer, jwksURL, caFile}
		if v, ok := byKey[key]; ok {
			return v, nil
		}
		var (
			v   *authn.Verifier
			err error
		)
		if caFile != "" {
			roots, caErr := loadCertPool(caFile)
			if caErr != nil {
				return nil, caErr
			}
			hc := httpx.New(jwksClientTimeout, roots)
			if lazy {
				v, err = authn.NewLazyVerifier(issuer, jwksURL, authn.WithHTTPClient(hc))
			} else {
				v, err = authn.NewVerifier(ctx, issuer, jwksURL, authn.WithHTTPClient(hc))
			}
		} else {
			v, err = build(ctx, issuer, jwksURL, lazy)
		}
		if err != nil {
			return nil, err
		}
		byKey[key] = v
		all = append(all, v)
		return v, nil
	}
	// The apiserver client is built on the first tokenreview issuer, so a broker that has none
	// never asks for a kubeconfig.
	var reviewer authn.TokenReviewer
	tokenReview := func() (authn.TokenReviewer, error) {
		if reviewer != nil {
			return reviewer, nil
		}
		if reviews == nil {
			return nil, errors.New("a tokenreview issuer needs the in-cluster client")
		}
		var err error
		if reviewer, err = reviews(); err != nil {
			return nil, err
		}
		return reviewer, nil
	}
	// machine returns the verifier behind one issuer: its JWKS, or the apiserver's TokenReview.
	machine := func(is config.IssuerConfig) (authn.RunVerifier, error) {
		if is.EffectiveMode() == config.IssuerModeTokenReview {
			tr, err := tokenReview()
			if err != nil {
				return nil, err
			}
			return authn.NewTokenReview(tr, time.Now), nil
		}
		return verifier(is.Issuer, is.JWKSURL, is.CAFile, false)
	}
	var issuers []authn.RunIssuer
	var roomTokens authn.RunVerifier
	var roomPatterns []*regexp.Regexp
	roomReview := cfg.RoomToolsAuth() == config.RoomToolsAuthTokenReview
	roomJWKS := cfg.RoomToolsAuth() == config.RoomToolsAuthJWKS
	var roomJWKSVerifiers []authn.RunVerifier
	for _, is := range cfg.RunIssuers {
		v, err := machine(is)
		if err != nil {
			return auth{}, err
		}
		// config.Load compiled it with one capture group already.
		pattern := regexp.MustCompile(is.SubPattern)
		issuers = append(issuers, authn.RunIssuer{Verifier: v, SubPattern: pattern})
		if roomReview && is.EffectiveMode() == config.IssuerModeTokenReview {
			// Its own cache, over the client machine just built: config.Validate saw such an issuer.
			if roomTokens == nil {
				roomTokens = authn.NewTokenReview(reviewer, time.Now)
			}
			roomPatterns = append(roomPatterns, pattern)
		}
		if roomJWKS && is.EffectiveMode() == config.IssuerModeJWKS {
			roomJWKSVerifiers = append(roomJWKSVerifiers, v)
			roomPatterns = append(roomPatterns, pattern)
		}
	}
	if roomJWKS && len(roomJWKSVerifiers) > 0 {
		if len(roomJWKSVerifiers) == 1 {
			roomTokens = roomJWKSVerifiers[0]
		} else {
			roomTokens = multiRunVerifier(roomJWKSVerifiers)
		}
	}
	runs, err := authn.NewRuns(issuers...)
	if err != nil {
		return auth{}, err
	}
	// A nil RunVerifier is the intentional never-authenticating path: an absent system issuer
	// keeps the system routes at 401, and never stores a typed-nil *authn.Verifier in an interface.
	var sys authn.RunVerifier
	if is := cfg.SystemIssuer; is != nil {
		if sys, err = machine(*is); err != nil {
			return auth{}, err
		}
	}
	var bridges *authn.Systems
	if len(cfg.BridgePrincipals) > 0 {
		bridgeIss := cfg.BridgeIssuer
		if bridgeIss == nil {
			bridgeIss = cfg.SystemIssuer
		}
		if bridgeIss != nil {
			bv, err := machine(*bridgeIss)
			if err != nil {
				return auth{}, err
			}
			bridges = authn.NewBridge(bv, cfg.BridgePrincipals)
		}
	}
	h := cfg.Human
	var hv *authn.Verifier
	if h.EffectiveMode() != config.HumanModeLocal { // local mode has no IdP: nothing to verify, nothing to refresh
		var err error
		if hv, err = verifier(h.Issuer, h.JWKSURL, "", true); err != nil {
			return auth{}, err
		}
	}
	// An issuer behind two JWKS URLs is one series: the fresher fetch.
	lastRefresh := map[string]func() time.Time{}
	for key, v := range byKey {
		if prev, ok := lastRefresh[key[0]]; ok {
			lastRefresh[key[0]] = func() time.Time { return later(prev(), v.LastRefresh()) }
		} else {
			lastRefresh[key[0]] = v.LastRefresh
		}
	}
	if err := m.WatchJWKS(lastRefresh); err != nil {
		return auth{}, err
	}
	var humans humanapi.Authenticator
	if h.EffectiveMode() == config.HumanModeLocal {
		groups := h.EffectiveGroups()
		humans = authn.NewLocal(h.Origin, []string{groups.Admin, groups.Member})
	} else {
		var refused func(context.Context, string)
		if m != nil {
			refused = m.HumanRolesClaimRefused
		}
		humans = authn.NewHumansWith(hv, authn.HumanOptions{TokenUse: h.EffectiveTokenUse(),
			ZITADEL: h.EffectivePreset() == config.PresetZITADEL, Audience: humanAudience(h), RolesClaim: h.RolesClaim,
			Web: idFile(h.ClientIDFile), CLI: idFile(h.RoomctlClientIDFile), MCP: mcpClientFile(h), Origin: h.Origin, RolesRefused: refused})
	}
	var sponsored *authn.Sponsored
	if len(h.MCP.Sponsored) > 0 {
		clients := make([]authn.SponsoredClient, 0, len(h.MCP.Sponsored))
		for _, sp := range h.MCP.Sponsored {
			clients = append(clients, authn.SponsoredClient{Name: sp.Name, ClientID: idFile(sp.ClientIDFile)})
		}
		web, maku, mcp := idFile(h.ClientIDFile), idFile(h.RoomctlClientIDFile), mcpClientFile(h)
		sponsored = &authn.Sponsored{V: hv, Clients: clients, Exclude: func() []string { return []string{web(), maku(), mcp()} },
			Audience: humanAudience(h), ClientClaim: h.MCP.SponsoredClientClaim, Generic: h.EffectivePreset() == config.PresetGeneric}
	}
	return auth{runs: runs, bridges: bridges, systems: authn.NewSystems(sys, cfg.SystemPrincipals), humans: humans, verifiers: all,
		sponsored: sponsored, roomTokens: roomTokens, roomPatterns: roomPatterns}, nil
}

// humanAudience reads the aud value a human or sponsored access token must hold: the zitadel
// preset's project id, else the configured audience, from its file when one is set.
func humanAudience(h config.HumanConfig) func() string {
	switch {
	case h.EffectivePreset() == config.PresetZITADEL:
		return idFile(h.ProjectIDFile)
	case h.AudienceFile != "":
		return idFile(h.AudienceFile)
	}
	aud := h.Audience
	return func() string { return aud }
}

// mcpClientFile reads the direct connection's client id, or returns empty while it is off.
func mcpClientFile(h config.HumanConfig) func() string {
	if !h.MCP.Direct.Enabled {
		return func() string { return "" }
	}
	return idFile(h.MCP.Direct.ClientIDFile)
}

// idFile reads an id from a mounted file on every call, so an id the IdP mints
// anew needs no restart (Ruling AS-a). An unset or unreadable file reads as "",
// which refuses every token that needs it.
func idFile(path string) func() string {
	return func() string {
		if path == "" {
			return ""
		}
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(raw))
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// refresher is the one Verifier method refreshJWKS calls.
type refresher interface {
	Refresh(ctx context.Context) error
}

// refreshJWKS refreshes every verifier at start, which is a lazy one's first
// fetch (an eager one just fetched, so its refresh is a no-op), then each
// jwksRefreshEvery plus up to jwksJitter, on every replica (each verifies
// tokens), until ctx ends. A failed refresh keeps the held keys up to the stale
// cap and leaves LastRefresh, so its gauge ages; the cache logs the failure.
// after is the timer; nil means time.After.
func refreshJWKS(ctx context.Context, verifiers []refresher, after func(time.Duration) <-chan time.Time) error {
	if after == nil {
		after = time.After
	}
	for {
		for _, v := range verifiers {
			rctx, cancel := context.WithTimeout(ctx, jwksRefreshTimeout)
			_ = v.Refresh(rctx) // the cache logs a failure, with its URL
			cancel()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-after(jwksRefreshEvery + jitter(jwksJitter)):
		}
	}
}

// jitter is a uniform duration in [0, upTo).
func jitter(upTo time.Duration) time.Duration {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(upTo)))
	if err != nil {
		return 0
	}
	return time.Duration(n.Int64())
}
