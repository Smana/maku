// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func gitHubApp(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "slug": "maku-demo", "name": "maku-demo"})
}

func gitHubInstallation(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "app_id": 1, "account": map[string]any{"id": 1, "login": "owner"}})
}

// gitHubInstallationToken grants what a scoped request asks, as GitHub does: the factory's minter
// refuses a token whose permissions or repositories differ from its request (v4 D10). An unscoped
// request gets the installation's own.
func gitHubInstallationToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	perms := body.Permissions
	if len(perms) == 0 {
		perms = map[string]string{"contents": "write", "issues": "write", "metadata": "read", "pull_requests": "write"}
	}
	repos := []map[string]string{}
	for _, name := range body.Repositories {
		if !strings.Contains(name, "/") {
			name = "owner/" + name
		}
		repos = append(repos, map[string]string{"full_name": name})
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":                "e2e-installation-access",
		"expires_at":           time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"permissions":          perms,
		"repositories":         repos,
		"repository_selection": "selected",
	})
}

// gitHubRevokeToken is DELETE /installation/token: the minter revokes a run's token when it ends.
func gitHubRevokeToken(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

// gitHubInstallationGrants is the installation's permissions: every App table the factory's preflight
// checks (apps), granted.
func gitHubInstallationGrants(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "app_id": 1, "permissions": map[string]string{
		"actions": "write", "checks": "write", "contents": "write", "issues": "write", "pull_requests": "write",
		"statuses": "write", "workflows": "write", "metadata": "read",
	}})
}

// gitHubBranchRules is the default branch's ruleset: maku/merge-gate required from App 1 (D11), as
// the wizard's github/ruleset-merge-gate.json creates it.
func gitHubBranchRules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []map[string]any{{
		"type": "required_status_checks", "ruleset_id": 1, "ruleset_source_type": "Repository", "ruleset_source": "owner/repo",
		"parameters": map[string]any{"strict_required_status_checks_policy": false,
			"required_status_checks": []map[string]any{{"context": "maku/merge-gate", "integration_id": 1}}},
	}})
}

func gitHubRepository(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"id": 1, "name": "repo", "full_name": "owner/repo", "private": false, "visibility": "public",
		"owner": map[string]any{"id": 1, "login": "owner"}, "default_branch": "main",
	})
}

func (s *Stub) gitHubUserByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	p, ok := s.personaByGitHubID(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": p.GitHubID, "login": p.GitHubLogin, "type": "User"})
}

func (s *Stub) gitHubUserByLogin(w http.ResponseWriter, r *http.Request) {
	p, ok := s.personaByGitHubLogin(r.PathValue("login"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": p.GitHubID, "login": p.GitHubLogin, "type": "User"})
}

func (s *Stub) gitHubPermission(w http.ResponseWriter, r *http.Request) {
	p, ok := s.personaByGitHubLogin(r.PathValue("user"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"permission": p.Permission, "role_name": p.Permission,
		"user": map[string]any{"id": p.GitHubID, "login": p.GitHubLogin},
	})
}
