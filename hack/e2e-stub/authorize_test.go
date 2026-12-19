// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// v4 step 6 (Task 9): the stub is an OIDC issuer a web front door (oauth2-proxy) can sign a person in
// at: the authorization endpoint answers at once with a code, and the token endpoint redeems it, once,
// for an ID token naming the client and the request's nonce.
func TestAuthorizationCodeFlow(t *testing.T) {
	_, ts := newStubServer(t)
	_, raw := request(t, ts, http.MethodGet, "/.well-known/openid-configuration", nil)
	if disc := decodeResponse[map[string]any](t, raw); disc["authorization_endpoint"] != stubIssuer+"/oauth/v2/authorize" {
		t.Fatalf("discovery has no authorization endpoint: %v", disc)
	}
	client := ts.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// get answers the authorization endpoint's status and Location for the query q.
	get := func(q string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/oauth/v2/authorize?"+q, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode, resp.Header.Get("Location")
	}
	status, location := get("response_type=code&client_id=rooms-web&redirect_uri=https%3A%2F%2Frooms.e2e.test%2Foauth2%2Fcallback&state=s1&nonce=n1")
	if status != http.StatusFound {
		t.Fatalf("authorize status %d", status)
	}
	loc, err := url.Parse(location)
	if err != nil || loc.Host != "rooms.e2e.test" || loc.Path != "/oauth2/callback" || loc.Query().Get("state") != "s1" || loc.Query().Get("code") == "" {
		t.Fatalf("redirect %q", location)
	}
	for _, q := range []string{
		"response_type=code&redirect_uri=https%3A%2F%2Fx.test%2Fcb&state=s",              // no client
		"response_type=code&client_id=c&state=s",                                         // no redirect
		"response_type=token&client_id=c&redirect_uri=https%3A%2F%2Fx.test%2Fcb&state=s", // not the code flow
	} {
		if status, _ := get(q); status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", q, status)
		}
	}

	redeem := func(code string) (int, map[string]any) {
		t.Helper()
		form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"https://rooms.e2e.test/oauth2/callback"}}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth("rooms-web", "secret")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}
	status, tok := redeem(loc.Query().Get("code"))
	if status != http.StatusOK {
		t.Fatalf("redeem status %d %v", status, tok)
	}
	_, c := claimsOf(t, tok["id_token"].(string))
	if c["iss"] != stubIssuer || c["aud"] != "rooms-web" || c["nonce"] != "n1" || c["sub"] != "dev" || c["email"] != "dev@e2e.test" ||
		c["email_verified"] != true || !reflect.DeepEqual(c["groups"], []any{"agents-admin"}) {
		t.Fatalf("ID token %v", c)
	}
	if at, _ := tok["access_token"].(string); at == "" || at == tok["id_token"] {
		t.Fatalf("access token %q must be present and differ from the ID token", at)
	}
	if status, _ := redeem(loc.Query().Get("code")); status != http.StatusBadRequest {
		t.Fatalf("a code redeemed twice: %d, want 400", status)
	}
	if status, _ := redeem("unknown"); status != http.StatusBadRequest {
		t.Fatalf("an unknown code: %d, want 400", status)
	}
}

// The minted ID token can carry an email, and its groups under a nested claim (Task 9's X5).
func TestTestIDTokenEmailAndNestedGroups(t *testing.T) {
	_, ts := newStubServer(t)
	_, raw := request(t, ts, http.MethodGet, "/test/id-token?sub=alice&aud=maku-cli&groups=agents-member&email=alice@e2e.test&groupsClaim=realm_access.roles", nil)
	_, c := claimsOf(t, decodeResponse[map[string]string](t, raw)["id_token"])
	if c["email"] != "alice@e2e.test" || c["email_verified"] != true || c["groups"] != nil ||
		!reflect.DeepEqual(c["realm_access"], map[string]any{"roles": []any{"agents-member"}}) {
		t.Fatalf("%v", c)
	}
}

func TestAuthorizationCodeFlowMultiPersona(t *testing.T) {
	_, ts := newStubServer(t)
	client := ts.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	cases := []struct {
		persona string
		email   string
		groups  []any
	}{
		{persona: "alice", email: "alice@e2e.test", groups: []any{"agents-admin"}},
		{persona: "bob", email: "bob@e2e.test", groups: []any{"agents-member"}},
		{persona: "carol", email: "carol@e2e.test", groups: []any{"agents-member"}},
	}
	for _, tc := range cases {
		t.Run(tc.persona, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet,
				ts.URL+"/oauth/v2/authorize?response_type=code&client_id=rooms-web&redirect_uri=https%3A%2F%2Frooms.e2e.test%2Foauth2%2Fcallback&state=s1&nonce=n1&persona="+tc.persona, nil)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("authorize status = %d, want 302", resp.StatusCode)
			}
			loc, err := url.Parse(resp.Header.Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			form := url.Values{"grant_type": {"authorization_code"}, "code": {loc.Query().Get("code")}, "redirect_uri": {"https://rooms.e2e.test/oauth2/callback"}}
			tokenReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/token", strings.NewReader(form.Encode()))
			tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			tokenReq.SetBasicAuth("rooms-web", "secret")
			tokenResp, err := client.Do(tokenReq)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tokenResp.Body.Close() }()
			if tokenResp.StatusCode != http.StatusOK {
				t.Fatalf("redeem status = %d, want 200", tokenResp.StatusCode)
			}
			var tok map[string]any
			if err := json.NewDecoder(tokenResp.Body).Decode(&tok); err != nil {
				t.Fatal(err)
			}
			_, idClaims := claimsOf(t, tok["id_token"].(string))
			if idClaims["sub"] != tc.persona || idClaims["email"] != tc.email || !reflect.DeepEqual(idClaims["groups"], tc.groups) {
				t.Fatalf("id_token claims = %v", idClaims)
			}
			_, atClaims := claimsOf(t, tok["access_token"].(string))
			if atClaims["sub"] != tc.persona || !reflect.DeepEqual(atClaims["groups"], tc.groups) {
				t.Fatalf("access_token claims = %v", atClaims)
			}
		})
	}
	t.Run("unknown_persona", func(t *testing.T) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet,
			ts.URL+"/oauth/v2/authorize?response_type=code&client_id=rooms-web&redirect_uri=https%3A%2F%2Frooms.e2e.test%2Foauth2%2Fcallback&state=s1&persona=mallory", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("unknown persona authorize status = %d, want 400", resp.StatusCode)
		}
	})
}
