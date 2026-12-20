// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/metrics"
)

const (
	clusterIssuer = "https://oidc.example.test/id/X"
	humanIssuer   = "https://auth.example.test"
)

func writeID(t *testing.T, path, id string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Ruling AQ: the human verifier joins the refreshed and gauged set; Ruling AS-a:
// its ids are read at use, so a new ZITADEL build needs no restart.
func TestAuthenticators(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	clientFile, projectFile := filepath.Join(dir, "client-id"), filepath.Join(dir, "project-id")
	writeID(t, clientFile, "web-1")
	writeID(t, projectFile, "project-1")
	cfg := config.Config{
		RunIssuers:   []config.IssuerConfig{{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys", SubPattern: `^run-(\w+)$`}},
		SystemIssuer: &config.IssuerConfig{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys"},
		Human: config.HumanConfig{Issuer: humanIssuer, JWKSURL: humanIssuer + "/oauth/v2/keys",
			ClientIDFile: clientFile, ProjectIDFile: projectFile, Origin: "https://rooms.example.test"},
	}
	var built []string
	build := func(_ context.Context, issuer, jwksURL string, lazy bool) (*authn.Verifier, error) {
		built = append(built, fmt.Sprint(issuer, " ", jwksURL, " lazy=", lazy))
		return authn.NewVerifierWithKeyfunc(issuer, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }), nil
	}
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := authenticators(t.Context(), cfg, m, build, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{clusterIssuer + " " + clusterIssuer + "/keys lazy=false", humanIssuer + " " + humanIssuer + "/oauth/v2/keys lazy=true"}
	if !slices.Equal(built, want) || len(a.verifiers) != 2 || a.runs == nil || a.systems == nil || a.humans == nil {
		t.Fatalf("built %v, %d verifiers; want one per issuer, the human one lazy and refreshed too", built, len(a.verifiers))
	}
	token := func(client, project string) string {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodRS256, authn.Claims{
			RegisteredClaims: jwt.RegisteredClaims{Issuer: humanIssuer, Subject: "2918", Audience: jwt.ClaimStrings{client, project},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
			AuthorizedParty: client,
		}).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	humans, ok := a.humans.(*authn.Humans) // oidc mode builds the concrete verifier
	if !ok {
		t.Fatalf("oidc mode must build *authn.Humans, got %T", a.humans)
	}
	if _, err := humans.VerifyHuman(t.Context(), token("web-1", "project-1")); err != nil {
		t.Fatalf("the ids read from the files: %v", err)
	}
	writeID(t, clientFile, "web-2")
	writeID(t, projectFile, "project-2")
	if _, err := humans.VerifyHuman(t.Context(), token("web-1", "project-1")); !errors.Is(err, authn.ErrUnauthenticated) {
		t.Fatalf("the previous build's ids: %v", err)
	}
	if _, err := humans.VerifyHuman(t.Context(), token("web-2", "project-2")); err != nil {
		t.Fatalf("a rewritten file takes effect without a restart: %v", err)
	}
	if err := os.Remove(projectFile); err != nil {
		t.Fatal(err)
	}
	if _, err := humans.VerifyHuman(t.Context(), token("web-2", "project-2")); !errors.Is(err, authn.ErrUnauthenticated) {
		t.Fatalf("an unreadable project id refuses: %v", err)
	}
}

// A machine issuer the broker cannot reach fails the rollout; the humans' IdP
// never does, so ZITADEL down cannot take :8443 with it (FORWARD 2.6).
func TestAuthenticatorsFailsOnlyOnAMachineIssuer(t *testing.T) {
	cfg := config.Config{
		RunIssuers:   []config.IssuerConfig{{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys", SubPattern: `^run-(\w+)$`}},
		SystemIssuer: &config.IssuerConfig{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys"},
		Human:        config.HumanConfig{Issuer: humanIssuer, JWKSURL: humanIssuer + "/oauth/v2/keys"},
	}
	down := errors.New("jwks unreachable")
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		down string
		want error
	}{
		"the cluster issuer": {clusterIssuer, down},
		"the humans' IdP":    {humanIssuer, nil},
	} {
		t.Run(name, func(t *testing.T) {
			build := func(_ context.Context, issuer, _ string, lazy bool) (*authn.Verifier, error) {
				// jwksVerifier's contract: only an eager build fetches, so only it fails.
				if issuer == c.down && !lazy {
					return nil, down
				}
				return authn.NewVerifierWithKeyfunc(issuer, func(*jwt.Token) (any, error) { return nil, errors.New("unused") }), nil
			}
			if _, err := authenticators(t.Context(), cfg, m, build, nil); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

// jwksVerifier fetches at construction only when eager.
func TestJWKSVerifier(t *testing.T) {
	build := jwksVerifier(slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const unreachable = "https://127.0.0.1:1/keys"
	if _, err := build(ctx, humanIssuer, unreachable, true); err != nil {
		t.Fatalf("lazy, an unreachable issuer: %v", err)
	}
	if _, err := build(ctx, clusterIssuer, unreachable, false); err == nil {
		t.Fatal("eager, an unreachable issuer was accepted")
	}
}

type noReviewer struct{}

func (noReviewer) Create(context.Context, *authv1.TokenReview, metav1.CreateOptions) (*authv1.TokenReview, error) {
	return nil, errors.New("unused")
}

func TestAuthenticatorsTokenReviewIssuer(t *testing.T) {
	cfg := config.Config{
		RunIssuers: []config.IssuerConfig{{Mode: config.IssuerModeTokenReview, SubPattern: `^system:serviceaccount:agents:run-([a-z2-7]{8})$`}},
		Human:      config.HumanConfig{Issuer: humanIssuer, JWKSURL: humanIssuer + "/oauth/v2/keys"},
	}
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	var built int
	build := func(_ context.Context, issuer, _ string, _ bool) (*authn.Verifier, error) {
		built++
		return authn.NewVerifierWithKeyfunc(issuer, func(*jwt.Token) (any, error) { return nil, errors.New("unused") }), nil
	}
	if _, err := authenticators(t.Context(), cfg, m, build, nil); err == nil {
		t.Fatal("a tokenreview issuer without a client must be refused")
	}
	a, err := authenticators(t.Context(), cfg, m, build, func() (authn.TokenReviewer, error) { return noReviewer{}, nil })
	if err != nil || a.runs == nil {
		t.Fatalf("authenticators: %v", err)
	}
	if built != 1 { // the human verifier only: the run issuer has no JWKS
		t.Fatalf("built %d JWKS verifiers, want only the human one", built)
	}
}

func startES256JWKSServer(t *testing.T) (*httptest.Server, *ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	xb, yb := make([]byte, 32), make([]byte, 32)
	key.X.FillBytes(xb)
	key.Y.FillBytes(yb)
	jwksBody, err := json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "EC",
			"crv": "P-256",
			"alg": "ES256",
			"use": "sig",
			"kid": "k1",
			"x":   base64.RawURLEncoding.EncodeToString(xb),
			"y":   base64.RawURLEncoding.EncodeToString(yb),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwksBody)
	}))
	t.Cleanup(srv.Close)
	caPath := filepath.Join(t.TempDir(), "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return srv, key, caPath
}

func TestAuthenticatorsCustomCAFileAndJWKS(t *testing.T) {
	const idp = "https://idp.ate-system.svc"
	srv, ecKey, caPath := startES256JWKSServer(t)
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)

	// Without caFile, the self-signed TLS server is refused by the system pool.
	noCA := config.Config{
		RunIssuers: []config.IssuerConfig{{
			Issuer:     idp,
			JWKSURL:    srv.URL + "/.well-known/jwks.json",
			SubPattern: `^actor/maku-public/run-([a-z2-7]{8})$`,
		}},
		Human: localHuman(),
	}
	if _, err := authenticators(t.Context(), noCA, m, jwksVerifier(log), nil); err == nil {
		t.Fatal("expected TLS failure without caFile")
	}

	// With caFile and roomTools.auth: jwks, the JWKS is fetched and roomTokens verifies ES256 tokens.
	withCA := config.Config{
		RunIssuers: []config.IssuerConfig{{
			Issuer:     idp,
			JWKSURL:    srv.URL + "/.well-known/jwks.json",
			CAFile:     caPath,
			SubPattern: `^actor/maku-public/run-([a-z2-7]{8})$`,
		}},
		RoomTools: &config.RoomToolsConfig{Auth: config.RoomToolsAuthJWKS},
		Human:     localHuman(),
	}
	a, err := authenticators(t.Context(), withCA, m, jwksVerifier(log), nil)
	if err != nil {
		t.Fatalf("authenticators with caFile: %v", err)
	}
	if a.roomTokens == nil || len(a.roomPatterns) != 1 || len(a.verifiers) != 1 {
		t.Fatalf("roomTokens=%v patterns=%d verifiers=%d", a.roomTokens != nil, len(a.roomPatterns), len(a.verifiers))
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.RegisteredClaims{
		Issuer:    idp,
		Subject:   "actor/maku-public/run-abcdefgh",
		Audience:  jwt.ClaimStrings{authn.AudienceRoomTools},
		IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
	})
	tok.Header["kid"] = "k1"
	signed, err := tok.SignedString(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.roomTokens.Verify(t.Context(), signed, authn.AudienceRoomTools)
	if err != nil || c.Subject != "actor/maku-public/run-abcdefgh" {
		t.Fatalf("roomTokens.Verify: %+v %v", c, err)
	}
}

func TestAuthenticatorsBridgePrincipals(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	build := func(_ context.Context, issuer, _ string, _ bool) (*authn.Verifier, error) {
		return authn.NewVerifierWithKeyfunc(issuer, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }), nil
	}
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	const bridgeSub = "system:serviceaccount:agent-system:maku-bridge"
	cfg := config.Config{
		RunIssuers:       []config.IssuerConfig{{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys", SubPattern: `^run-(\w+)$`}},
		SystemIssuer:     &config.IssuerConfig{Issuer: clusterIssuer, JWKSURL: clusterIssuer + "/keys"},
		BridgePrincipals: map[string]string{bridgeSub: "system:bridge"},
		Human:            localHuman(),
	}
	a, err := authenticators(t.Context(), cfg, m, build, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.bridges == nil {
		t.Fatal("expected a.bridges to be wired when bridgePrincipals is set")
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer:    clusterIssuer,
		Subject:   bridgeSub,
		Audience:  jwt.ClaimStrings{authn.AudienceBridge},
		IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
	}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/bridge/hello", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	p, err := a.bridges.Authenticate(req)
	if err != nil || p.ID != "system:bridge" {
		t.Fatalf("a.bridges.Authenticate: %+v %v", p, err)
	}
}
