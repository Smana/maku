// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"testing"
	"time"
)

func TestGitHubReads(t *testing.T) {
	_, ts := newStubServer(t)

	status, raw := request(t, ts, http.MethodGet, "/app", nil)
	if status != http.StatusOK {
		t.Fatalf("App status = %d", status)
	}
	app := decodeResponse[struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
	}](t, raw)
	if app.ID != 1 || app.Slug != "maku-demo" {
		t.Errorf("App = %+v", app)
	}

	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/installation", nil)
	if status != http.StatusOK {
		t.Fatalf("installation status = %d", status)
	}
	installation := decodeResponse[struct {
		ID int64 `json:"id"`
	}](t, raw)
	if installation.ID != 1 {
		t.Errorf("installation = %+v", installation)
	}

	status, raw = request(t, ts, http.MethodPost, "/app/installations/1/access_tokens", []byte(`{"repositories":["repo"],"permissions":{"pull_requests":"write"}}`))
	if status != http.StatusCreated {
		t.Fatalf("installation token status = %d", status)
	}
	token := decodeResponse[struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}](t, raw)
	if token.Token == "" || !token.ExpiresAt.After(time.Now()) {
		t.Errorf("installation token = %+v", token)
	}

	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo", nil)
	if status != http.StatusOK {
		t.Fatalf("repository status = %d", status)
	}
	repository := decodeResponse[struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		FullName   string `json:"full_name"`
		Private    bool   `json:"private"`
		Visibility string `json:"visibility"`
	}](t, raw)
	if repository.ID != 1 || repository.Name != "repo" || repository.FullName != "owner/repo" || repository.Private || repository.Visibility != "public" {
		t.Errorf("repository = %+v", repository)
	}

	status, raw = request(t, ts, http.MethodGet, "/user/123", nil)
	if status != http.StatusOK {
		t.Fatalf("GitHub user status = %d", status)
	}
	user := decodeResponse[struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}](t, raw)
	if user.ID != 123 || user.Login != "dev" {
		t.Errorf("GitHub user = %+v", user)
	}

	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/collaborators/dev/permission", nil)
	if status != http.StatusOK {
		t.Fatalf("permission status = %d", status)
	}
	permission := decodeResponse[struct {
		Permission string `json:"permission"`
	}](t, raw)
	if permission.Permission != "write" {
		t.Errorf("permission = %+v", permission)
	}
}

// A scoped request is granted exactly its scope, as GitHub grants it: the factory's minter refuses a
// token whose permissions or repositories differ (v4 D10), and revokes it on DELETE /installation/token.
func TestInstallationTokenGrantsTheScopeAsked(t *testing.T) {
	_, ts := newStubServer(t)
	status, raw := request(t, ts, http.MethodPost, "/app/installations/1/access_tokens",
		[]byte(`{"repositories":["repo"],"permissions":{"contents":"read","pull_requests":"read"}}`))
	if status != http.StatusCreated {
		t.Fatalf("installation token status = %d", status)
	}
	got := decodeResponse[struct {
		Permissions  map[string]string `json:"permissions"`
		Repositories []struct {
			FullName string `json:"full_name"`
		} `json:"repositories"`
	}](t, raw)
	if len(got.Permissions) != 2 || got.Permissions["contents"] != "read" || got.Permissions["pull_requests"] != "read" {
		t.Errorf("permissions %v, want exactly the asked contents:read, pull_requests:read", got.Permissions)
	}
	if len(got.Repositories) != 1 || got.Repositories[0].FullName != "owner/repo" {
		t.Errorf("repositories %+v, want owner/repo", got.Repositories)
	}
	if status, _ := request(t, ts, http.MethodDelete, "/installation/token", nil); status != http.StatusNoContent {
		t.Errorf("revoke status = %d, want 204", status)
	}
}

// The install jobs' preflight (v4 step 7, PR F): the installation's permissions grant every App
// table the factory checks, and the default branch's ruleset requires maku/merge-gate from App 1.
func TestGitHubPreflightReads(t *testing.T) {
	_, ts := newStubServer(t)
	status, raw := request(t, ts, http.MethodGet, "/app/installations/1", nil)
	if status != http.StatusOK {
		t.Fatalf("installation status = %d", status)
	}
	inst := decodeResponse[struct {
		Permissions map[string]string `json:"permissions"`
	}](t, raw)
	for _, p := range []string{"actions", "checks", "contents", "issues", "pull_requests", "statuses"} {
		if inst.Permissions[p] != "write" {
			t.Errorf("permission %s = %q", p, inst.Permissions[p])
		}
	}
	if inst.Permissions["metadata"] != "read" {
		t.Errorf("metadata = %q", inst.Permissions["metadata"])
	}
	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/rules/branches/main", nil)
	if status != http.StatusOK {
		t.Fatalf("rules status = %d", status)
	}
	rules := decodeResponse[[]struct {
		Type       string `json:"type"`
		Parameters struct {
			RequiredStatusChecks []struct {
				Context       string `json:"context"`
				IntegrationID int64  `json:"integration_id"`
			} `json:"required_status_checks"`
		} `json:"parameters"`
	}](t, raw)
	if len(rules) != 1 || rules[0].Type != "required_status_checks" || len(rules[0].Parameters.RequiredStatusChecks) != 1 ||
		rules[0].Parameters.RequiredStatusChecks[0].Context != "maku/merge-gate" || rules[0].Parameters.RequiredStatusChecks[0].IntegrationID != 1 {
		t.Errorf("rules = %+v", rules)
	}
}

func TestGitHubMultiPersonaPermissionsAndUsers(t *testing.T) {
	stub, ts := newStubServer(t)
	cases := []struct {
		login      string
		id         int64
		permission string
		maintainer bool
	}{
		{login: "alice", id: 1001, permission: "admin", maintainer: true},
		{login: "bob", id: 1002, permission: "write", maintainer: true},
		{login: "carol", id: 1003, permission: "read", maintainer: false},
		{login: "dev", id: 123, permission: "write", maintainer: true},
	}
	for _, tc := range cases {
		t.Run(tc.login, func(t *testing.T) {
			status, raw := request(t, ts, http.MethodGet, "/repos/owner/repo/collaborators/"+tc.login+"/permission", nil)
			if status != http.StatusOK {
				t.Fatalf("permission status = %d, body = %s", status, raw)
			}
			perm := decodeResponse[struct {
				Permission string `json:"permission"`
				RoleName   string `json:"role_name"`
				User       struct {
					ID    int64  `json:"id"`
					Login string `json:"login"`
				} `json:"user"`
			}](t, raw)
			if perm.Permission != tc.permission || perm.RoleName != tc.permission ||
				perm.User.ID != tc.id || perm.User.Login != tc.login {
				t.Fatalf("permission = %+v", perm)
			}

			status, raw = request(t, ts, http.MethodGet, "/users/"+tc.login, nil)
			if status != http.StatusOK {
				t.Fatalf("users/%s status = %d, body = %s", tc.login, status, raw)
			}
			user := decodeResponse[struct {
				ID    int64  `json:"id"`
				Login string `json:"login"`
				Type  string `json:"type"`
			}](t, raw)
			if user.ID != tc.id || user.Login != tc.login || user.Type != "User" {
				t.Fatalf("user by login = %+v", user)
			}
		})
	}

	t.Run("user_by_id", func(t *testing.T) {
		for _, tc := range []struct {
			path  string
			id    int64
			login string
		}{
			{path: "/user/1001", id: 1001, login: "alice"},
			{path: "/user/1002", id: 1002, login: "bob"},
			{path: "/user/1003", id: 1003, login: "carol"},
		} {
			status, raw := request(t, ts, http.MethodGet, tc.path, nil)
			if status != http.StatusOK {
				t.Fatalf("%s status = %d, body = %s", tc.path, status, raw)
			}
			u := decodeResponse[struct {
				ID    int64  `json:"id"`
				Login string `json:"login"`
			}](t, raw)
			if u.ID != tc.id || u.Login != tc.login {
				t.Fatalf("%s = %+v", tc.path, u)
			}
		}
	})

	t.Run("case_insensitive_login", func(t *testing.T) {
		status, raw := request(t, ts, http.MethodGet, "/repos/owner/repo/collaborators/ALICE/permission", nil)
		if status != http.StatusOK {
			t.Fatalf("status = %d, body = %s", status, raw)
		}
		perm := decodeResponse[struct {
			Permission string `json:"permission"`
		}](t, raw)
		if perm.Permission != "admin" {
			t.Fatalf("permission = %q, want admin", perm.Permission)
		}
	})

	t.Run("unknown_user_404", func(t *testing.T) {
		for _, path := range []string{
			"/repos/owner/repo/collaborators/mallory/permission",
			"/users/mallory",
			"/user/9999",
		} {
			if status, _ := request(t, ts, http.MethodGet, path, nil); status != http.StatusNotFound {
				t.Errorf("%s status = %d, want 404", path, status)
			}
		}
	})

	t.Run("personas_introspection", func(t *testing.T) {
		status, raw := request(t, ts, http.MethodGet, "/__personas", nil)
		if status != http.StatusOK {
			t.Fatalf("GET /__personas status = %d, body = %s", status, raw)
		}
		got := decodeResponse[map[string]struct {
			Permission string `json:"permission"`
			Maintainer bool   `json:"maintainer"`
		}](t, raw)
		for _, tc := range cases {
			p, ok := got[tc.login]
			if !ok || p.Permission != tc.permission || p.Maintainer != tc.maintainer {
				t.Errorf("persona %s = %+v (ok=%v), want permission=%s maintainer=%v", tc.login, p, ok, tc.permission, tc.maintainer)
			}
		}
	})

	t.Run("custom_persona_override", func(t *testing.T) {
		stub.SetPersona(Persona{
			Sub:         "dana",
			Email:       "dana@e2e.test",
			Groups:      []string{"agents-member"},
			GitHubID:    1004,
			GitHubLogin: "dana",
			Permission:  "maintain",
			Maintainer:  true,
		})
		status, raw := request(t, ts, http.MethodGet, "/repos/owner/repo/collaborators/dana/permission", nil)
		if status != http.StatusOK {
			t.Fatalf("status = %d, body = %s", status, raw)
		}
		perm := decodeResponse[struct {
			Permission string `json:"permission"`
		}](t, raw)
		if perm.Permission != "maintain" {
			t.Fatalf("permission = %q, want maintain", perm.Permission)
		}
	})
}
