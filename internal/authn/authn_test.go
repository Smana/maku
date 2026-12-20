// SPDX-License-Identifier: Apache-2.0

package authn

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const runSub = "system:serviceaccount:agents:run-7f3cq2xz"

var runPattern = regexp.MustCompile(`^system:serviceaccount:agents:run-([a-z2-7]{8})$`)

func mustRuns(t *testing.T, issuers ...RunIssuer) *Runs {
	t.Helper()
	r, err := NewRuns(issuers...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewRunsRefuses(t *testing.T) {
	v := newSigner(t).verifier()
	cases := map[string][]RunIssuer{
		"no issuer":            nil,
		"no verifier":          {{SubPattern: runPattern}},
		"no pattern":           {{Verifier: v}},
		"no capture group":     {{Verifier: v, SubPattern: regexp.MustCompile(`^run-[a-z2-7]{8}$`)}},
		"two capture groups":   {{Verifier: v, SubPattern: regexp.MustCompile(`^(xplane)-run-([a-z2-7]{8})$`)}},
		"one good, one broken": {{Verifier: v, SubPattern: runPattern}, {Verifier: v}},
	}
	for name, issuers := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewRuns(issuers...); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

// Error text reaches logs; the subject claim must not ride along (package doc).
func TestRefusalsNeverEchoTheSubject(t *testing.T) {
	s := newSigner(t)
	const odd = "system:serviceaccount:elsewhere:not-a-run"
	runs := mustRuns(t, RunIssuer{Verifier: s.verifier(), SubPattern: runPattern})
	_, runErr := runs.Authenticate(request(t, s.token(t, issuer, odd, AudienceRun, time.Minute)))
	sys := NewSystems(s.verifier(), map[string]string{})
	_, sysErr := sys.Authenticate(request(t, s.token(t, issuer, odd, AudienceSystem, time.Minute)))
	for name, err := range map[string]error{"runs": runErr, "systems": sysErr} {
		if err == nil || strings.Contains(err.Error(), odd) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func request(t *testing.T, token string) *http.Request {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/bridge/hello", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func TestRunTokens(t *testing.T) {
	s := newSigner(t)
	runs := mustRuns(t, RunIssuer{Verifier: s.verifier(), SubPattern: runPattern})
	cases := map[string]struct {
		token string
		ok    bool
	}{
		"valid":            {s.token(t, issuer, runSub, AudienceRun, 10*time.Minute), true},
		"gateway audience": {s.token(t, issuer, runSub, "agent-router.implementer.public", 10*time.Minute), false},
		"other namespace":  {s.token(t, issuer, "system:serviceaccount:agent-system:run-7f3cq2xz", AudienceRun, 10*time.Minute), false},
		"expired":          {s.token(t, issuer, runSub, AudienceRun, -2*time.Minute), false},
		"foreign issuer":   {s.token(t, "https://oidc.eks.eu-west-1.amazonaws.com/id/OTHER", runSub, AudienceRun, 10*time.Minute), false},
		"system audience":  {s.token(t, issuer, runSub, AudienceSystem, 10*time.Minute), false},
		"no token":         {"", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := runs.Authenticate(request(t, c.token))
			if c.ok && (err != nil || p.ID != "agent:7f3cq2xz" || p.RunID != "7f3cq2xz" || p.Kind != "agent") {
				t.Errorf("%+v %v", p, err)
			}
			if !c.ok && !errors.Is(err, ErrUnauthenticated) {
				t.Errorf("accepted (%v)", err)
			}
		})
	}
}

// A pattern the caller forgot to anchor must not accept a subject that merely
// contains a run's name.
func TestRunSubjectMustMatchWhole(t *testing.T) {
	s := newSigner(t)
	runs := mustRuns(t, RunIssuer{Verifier: s.verifier(), SubPattern: regexp.MustCompile(`run-([a-z2-7]{8})`)})
	tok := s.token(t, issuer, "system:serviceaccount:evil:run-7f3cq2xz-x", AudienceRun, time.Minute)
	if _, err := runs.Authenticate(request(t, tok)); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("a partial subject match was accepted: %v", err)
	}
}

// Each issuer checks only its own tokens: another issuer's keys are never
// consulted, so a foreign kid cannot trigger a JWKS refresh there.
func TestRunsRouteByIssuer(t *testing.T) {
	a, b := newSigner(t), newSigner(t)
	const issuerB = "https://container.googleapis.com/v1/projects/p/locations/l/clusters/c"
	var aCalls int
	runs := mustRuns(t,
		RunIssuer{Verifier: NewVerifierWithKeyfunc(issuer, func(*jwt.Token) (any, error) {
			aCalls++
			return &a.key.PublicKey, nil
		}), SubPattern: runPattern},
		RunIssuer{Verifier: NewVerifierWithKeyfunc(issuerB, func(*jwt.Token) (any, error) {
			return &b.key.PublicKey, nil
		}), SubPattern: runPattern},
	)
	p, err := runs.Authenticate(request(t, b.token(t, issuerB, runSub, AudienceRun, time.Minute)))
	if err != nil || p.RunID != "7f3cq2xz" {
		t.Fatalf("%+v %v", p, err)
	}
	if aCalls != 0 {
		t.Fatalf("issuer A's keys were consulted %d times for issuer B's token", aCalls)
	}
}

func TestSystemTokens(t *testing.T) {
	s := newSigner(t)
	sys := NewSystems(s.verifier(), map[string]string{
		"system:serviceaccount:agent-system:agent-factory": "system:factory",
	})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/rooms/3kq7x2ma/events", nil)
	r.Header.Set("Authorization", "Bearer "+s.token(t, issuer, "system:serviceaccount:agent-system:agent-factory", AudienceSystem, time.Minute))
	if p, err := sys.Authenticate(r); err != nil || p.ID != "system:factory" || p.Kind != "system" {
		t.Fatalf("factory: %+v %v", p, err)
	}
	r.Header.Set("Authorization", "Bearer "+s.token(t, issuer, "system:serviceaccount:agent-system:intruder", AudienceSystem, time.Minute))
	if _, err := sys.Authenticate(r); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a valid but unlisted subject must be forbidden, got %v", err)
	}
	r.Header.Set("Authorization", "Bearer "+s.token(t, issuer, runSub, AudienceRun, time.Minute))
	if _, err := sys.Authenticate(r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("a run token on the system API must be unauthenticated, got %v", err)
	}
	r.Header.Del("Authorization")
	if _, err := sys.Authenticate(r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("no token: %v", err)
	}
}

func TestVerify(t *testing.T) {
	s := newSigner(t)
	clock := newClock()
	t0 := clock.now()
	v := s.verifier(WithClock(clock.now))
	at := func(d time.Duration) *jwt.NumericDate { return jwt.NewNumericDate(t0.Add(d)) }
	claims := func(mut func(*jwt.RegisteredClaims)) jwt.RegisteredClaims {
		c := jwt.RegisteredClaims{Issuer: issuer, Subject: runSub, Audience: jwt.ClaimStrings{AudienceRun},
			IssuedAt: at(-time.Minute), ExpiresAt: at(10 * time.Minute)}
		if mut != nil {
			mut(&c)
		}
		return c
	}
	rs256 := func(mut func(*jwt.RegisteredClaims)) string {
		return sign(t, jwt.SigningMethodRS256, s.key, "", claims(mut))
	}
	// The classic confusion: HS256 keyed with the RSA public key an attacker can read.
	pubDER, err := x509.MarshalPKIXPublicKey(&s.key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	valid := rs256(nil)
	tampered := valid[:len(valid)-4] + "AAAA"

	cases := map[string]struct {
		raw  string
		want error // nil accepts; every refusal must also be ErrUnauthenticated
	}{
		"valid":                       {raw: valid},
		"expired within the skew":     {raw: rs256(func(c *jwt.RegisteredClaims) { c.ExpiresAt = at(-20 * time.Second) })},
		"expired past the skew":       {raw: rs256(func(c *jwt.RegisteredClaims) { c.ExpiresAt = at(-31 * time.Second) }), want: ErrTokenExpired},
		"not before, within the skew": {raw: rs256(func(c *jwt.RegisteredClaims) { c.NotBefore = at(20 * time.Second) })},
		"not before, past the skew":   {raw: rs256(func(c *jwt.RegisteredClaims) { c.NotBefore = at(time.Minute) }), want: ErrTokenNotYetValid},
		"issued in the future":        {raw: rs256(func(c *jwt.RegisteredClaims) { c.IssuedAt = at(time.Minute) }), want: ErrTokenNotYetValid},
		"no expiry":                   {raw: rs256(func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }), want: ErrUnauthenticated},
		"several audiences, ours among them": {raw: rs256(func(c *jwt.RegisteredClaims) {
			c.Audience = jwt.ClaimStrings{"agent-router.implementer.public", AudienceRun, AudienceSystem}
		}), want: ErrWrongAudience},
		"wrong audience":               {raw: rs256(func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{AudienceSystem} }), want: ErrWrongAudience},
		"wrong issuer":                 {raw: rs256(func(c *jwt.RegisteredClaims) { c.Issuer = "https://evil.example" }), want: ErrWrongIssuer},
		"alg none":                     {raw: sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "", claims(nil)), want: ErrUnauthenticated},
		"HS256 keyed with the RSA key": {raw: sign(t, jwt.SigningMethodHS256, pubDER, "", claims(nil)), want: ErrUnauthenticated},
		"RS512 is not pinned":          {raw: sign(t, jwt.SigningMethodRS512, s.key, "", claims(nil)), want: ErrUnauthenticated},
		"tampered signature":           {raw: tampered, want: ErrUnauthenticated},
		"not a JWT":                    {raw: "not.a.jwt", want: ErrUnauthenticated},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := v.Verify(t.Context(), c.raw, AudienceRun)
			if c.want == nil {
				if err != nil || got.Subject != runSub {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if !errors.Is(err, c.want) || !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	if _, err := v.Verify(t.Context(), valid, ""); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("an empty audience must never match: %v", err)
	}
}

func TestBearer(t *testing.T) {
	cases := map[string]struct {
		header string
		want   string
	}{
		"bearer":          {"Bearer abc", "abc"},
		"scheme any case": {"bearer abc", "abc"},
		"no header":       {"", ""},
		"basic":           {"Basic abc", ""},
		"empty token":     {"Bearer ", ""},
		"no space":        {"Bearerabc", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			if c.header != "" {
				r.Header.Set("Authorization", c.header)
			}
			got, err := Bearer(r)
			if c.want == "" {
				if !errors.Is(err, ErrUnauthenticated) {
					t.Fatalf("accepted %q (%v)", got, err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

// A human's access token rides on the Principal; no format or log path shows it.
func TestPrincipalNeverPrintsTheAccessToken(t *testing.T) {
	const secret = "eyJhbGciOiJSUzI1NiJ9.access.token"
	p := Principal{Kind: "human", ID: "human:123", Sub: "123", AccessToken: secret}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("caller", "principal", p)
	for name, out := range map[string]string{
		"%v": fmt.Sprintf("%v", p), "%+v": fmt.Sprintf("%+v", p), "%#v": fmt.Sprintf("%#v", p), "slog": logged.String(),
	} {
		if strings.Contains(out, secret) {
			t.Errorf("%s shows the access token: %s", name, out)
		}
		if !strings.Contains(out, "human:123") {
			t.Errorf("%s lost the principal id: %s", name, out)
		}
	}
}

// claimsOf decodes a claim set as the verifier does, so RoleNames reads the raw claims.
func claimsOf(t *testing.T, raw string) *Claims {
	t.Helper()
	var c Claims
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func TestRoleNames(t *testing.T) {
	many := make([]string, 257)
	for i := range many {
		many[i] = fmt.Sprintf("g%d", i)
	}
	tooMany, _ := json.Marshal(map[string]any{"groups": many})
	tooLong, _ := json.Marshal(map[string]any{"groups": []string{strings.Repeat("a", 257)}})
	cases := []struct {
		name, claims, claim string
		want                []string
		reason              string // "" accepts
	}{
		{"an array", `{"groups":["a","b"]}`, "groups", []string{"a", "b"}, ""},
		{"a pointer (Keycloak)", `{"realm_access":{"roles":["x"]}}`, "/realm_access/roles", []string{"x"}, ""},
		{"a URL without a leading slash is a name (Auth0)", `{"https://ns.example/roles":["r"]}`, "https://ns.example/roles", []string{"r"}, ""},
		{"an object's keys (ZITADEL)", `{"urn:zitadel:iam:org:project:roles":{"agents-admin":{"1":"o"}}}`,
			"urn:zitadel:iam:org:project:roles", []string{"agents-admin"}, ""},
		{"a single string (Authentik)", `{"groups":"agents-member"}`, "groups", []string{"agents-member"}, ""},
		{"~1 and ~0 unescape", `{"a/b":{"c~d":["y"]}}`, "/a~1b/c~0d", []string{"y"}, ""},
		{"a number", `{"groups":3}`, "groups", nil, RolesClaimType},
		{"an array holding a number", `{"groups":["a",3]}`, "groups", nil, RolesClaimType},
		{"null", `{"groups":null}`, "groups", nil, RolesClaimType},
		{"257 names", string(tooMany), "groups", nil, RolesClaimBounds},
		{"a name over 256 bytes", string(tooLong), "groups", nil, RolesClaimBounds},
		{"absent", `{"sub":"2918"}`, "groups", nil, RolesClaimMissing},
		{"a pointer through a non-object", `{"realm_access":["roles"]}`, "/realm_access/roles", nil, RolesClaimMissing},
		{"an absent pointer", `{"realm_access":{}}`, "/realm_access/roles", nil, RolesClaimMissing},
		{"a bad escape", `{"a~2":["y"]}`, "/a~2", nil, RolesClaimMissing},
		// "" is today's GroupNames: groups, else the ZITADEL project roles' keys.
		{"the zitadel rule: groups", `{"groups":["g"],"urn:zitadel:iam:org:project:roles":{"r":{}}}`, "", []string{"g"}, ""},
		{"the zitadel rule: the project roles", `{"urn:zitadel:iam:org:project:roles":{"b":{},"a":{}}}`, "", []string{"a", "b"}, ""},
		{"the zitadel rule: neither", `{}`, "", []string{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := claimsOf(t, c.claims).RoleNames(c.claim)
			if c.reason == "" {
				if err != nil || !slices.Equal(got, c.want) {
					t.Fatalf("got %v, %v; want %v", got, err, c.want)
				}
				return
			}
			var rc *RolesClaimError
			if !errors.Is(err, ErrRolesClaim) || !errors.As(err, &rc) || rc.Reason != c.reason || got != nil {
				t.Fatalf("got %v, %v; want reason %s", got, err, c.reason)
			}
			// No claim value reaches an error string (package doc).
			if strings.Contains(err.Error(), "agents") || strings.Contains(err.Error(), "aaaa") {
				t.Fatalf("a claim value reached the error: %v", err)
			}
		})
	}
	// "" equals GroupNames on today's fixtures, decoded or built.
	for _, c := range []Claims{{Groups: []string{"g"}}, {}, {ProjectRoles: map[string]json.RawMessage{"b": nil, "a": nil}}} {
		got, err := c.RoleNames("")
		if err != nil || !slices.Equal(got, c.GroupNames()) {
			t.Fatalf("RoleNames(\"\") = %v, %v; GroupNames %v", got, err, c.GroupNames())
		}
	}
	// The zitadel rule keeps today's behaviour: no bound on the names (review of #524).
	if got, err := claimsOf(t, string(tooMany)).RoleNames(""); err != nil || len(got) != 257 {
		t.Fatalf("the zitadel rule dropped %d names: %v", len(got), err)
	}
	// A token whose groups claim is not an array verifies under the generic preset, which reads it
	// with RoleNames; the zitadel and machine paths refuse it whole, as before.
	s := newSigner(t)
	for _, groups := range []any{"agents-member", 3, map[string]any{"a": 1}} {
		raw := sign(t, jwt.SigningMethodRS256, s.key, "", jwt.MapClaims{"iss": issuer, "sub": "2918", "aud": "web",
			"exp": time.Now().Add(time.Hour).Unix(), "groups": groups})
		if _, err := s.verifier().parseGeneric(t.Context(), raw); err != nil {
			t.Fatalf("generic, groups %v: %v", groups, err)
		}
		if _, err := s.verifier().parseWith(t.Context(), raw); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("strict, groups %v: %v", groups, err)
		}
	}
	raw := sign(t, jwt.SigningMethodRS256, s.key, "", jwt.MapClaims{"iss": issuer, "sub": "2918", "aud": "web",
		"exp": time.Now().Add(time.Hour).Unix(), "urn:zitadel:iam:org:project:roles": []string{"x"}})
	if _, err := s.verifier().parseWith(t.Context(), raw); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("strict, an array of project roles: %v", err)
	}
	raw = sign(t, jwt.SigningMethodRS256, s.key, "", jwt.MapClaims{"iss": issuer, "sub": "2918", "aud": "web",
		"exp": time.Now().Add(time.Hour).Unix(), "groups": "agents-member"})
	c, err := s.verifier().parseGeneric(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.RoleNames("groups"); err != nil || !slices.Equal(got, []string{"agents-member"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestSubstrateActorJWTAndWorkerRefusal(t *testing.T) {
	const idp = "https://idp.ate-system.svc"
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v := NewVerifierWithKeyfunc(idp, func(*jwt.Token) (any, error) { return &ecKey.PublicKey, nil })
	now := time.Now()
	mint := func(sub string, aud ...string) string {
		t.Helper()
		return sign(t, jwt.SigningMethodES256, ecKey, "k1", jwt.RegisteredClaims{
			Issuer:    idp,
			Subject:   sub,
			Audience:  jwt.ClaimStrings(aud),
			IssuedAt:  jwt.NewNumericDate(now.Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(now.Add(10 * time.Minute)),
		})
	}

	t.Run("valid ES256 ActorJwt for room-tools", func(t *testing.T) {
		tok := mint("actor/maku-public/run-abcdefgh", AudienceRoomTools)
		c, err := v.Verify(t.Context(), tok, AudienceRoomTools)
		if err != nil || c.Subject != "actor/maku-public/run-abcdefgh" {
			t.Fatalf("got %+v, %v", c, err)
		}
	})

	t.Run("multi-audience with room-tools is refused", func(t *testing.T) {
		tok := mint("actor/maku-public/run-abcdefgh", AudienceRoomTools, "maku.public.tier-mid")
		if _, err := v.Verify(t.Context(), tok, AudienceRoomTools); !errors.Is(err, ErrWrongAudience) {
			t.Fatalf("got %v, want ErrWrongAudience", err)
		}
	})

	t.Run("worker-for-actor refused in Verify(AudienceRoomTools)", func(t *testing.T) {
		tok := mint("worker-for-actor/maku-public/run-abcdefgh", AudienceRoomTools)
		if _, err := v.Verify(t.Context(), tok, AudienceRoomTools); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("got %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("worker-for-actor refused in Runs.Authenticate even with overly broad SubPattern", func(t *testing.T) {
		broad := regexp.MustCompile(`^(?:worker-for-)?actor/maku-public/run-([a-z2-7]{8})$`)
		runs := mustRuns(t, RunIssuer{Verifier: v, SubPattern: broad})
		actorTok := mint("actor/maku-public/run-abcdefgh", AudienceRun)
		p, err := runs.Authenticate(request(t, actorTok))
		if err != nil || p.RunID != "abcdefgh" || p.ID != "agent:abcdefgh" {
			t.Fatalf("valid actor refused: %+v %v", p, err)
		}
		workerTok := mint("worker-for-actor/maku-public/run-abcdefgh", AudienceRun)
		_, err = runs.Authenticate(request(t, workerTok))
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("worker-for-actor accepted: %v", err)
		}
		if strings.Contains(err.Error(), "maku-public") || strings.Contains(err.Error(), "abcdefgh") {
			t.Fatalf("error leaked subject: %v", err)
		}
	})
}

func TestBridgeTokens(t *testing.T) {
	s := newSigner(t)
	const bridgeSub = "system:serviceaccount:agent-system:maku-bridge"
	b := NewBridge(s.verifier(), map[string]string{bridgeSub: "system:bridge"})

	t.Run("valid bridge token", func(t *testing.T) {
		r := request(t, s.token(t, issuer, bridgeSub, AudienceBridge, time.Minute))
		p, err := b.Authenticate(r)
		if err != nil || p.ID != "system:bridge" || p.Kind != "system" || p.Sub != bridgeSub {
			t.Fatalf("got %+v, %v", p, err)
		}
	})

	t.Run("unlisted subject is forbidden", func(t *testing.T) {
		r := request(t, s.token(t, issuer, "system:serviceaccount:agent-system:other", AudienceBridge, time.Minute))
		if _, err := b.Authenticate(r); !errors.Is(err, ErrForbidden) {
			t.Fatalf("got %v, want ErrForbidden", err)
		}
	})

	for name, aud := range map[string]string{
		"run audience":        AudienceRun,
		"system audience":     AudienceSystem,
		"room-tools audience": AudienceRoomTools,
	} {
		t.Run(name+" is rejected", func(t *testing.T) {
			r := request(t, s.token(t, issuer, bridgeSub, aud, time.Minute))
			if _, err := b.Authenticate(r); !errors.Is(err, ErrWrongAudience) {
				t.Fatalf("got %v, want ErrWrongAudience", err)
			}
		})
	}

	t.Run("nil verifier refuses", func(t *testing.T) {
		nilBridge := NewBridge(nil, map[string]string{bridgeSub: "system:bridge"})
		r := request(t, s.token(t, issuer, bridgeSub, AudienceBridge, time.Minute))
		if _, err := nilBridge.Authenticate(r); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("got %v, want ErrUnauthenticated", err)
		}
	})
}
