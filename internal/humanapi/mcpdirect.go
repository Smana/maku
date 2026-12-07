// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
)

func (s *Server) mcpClient() string {
	if !s.MCPDirect || s.MCPClient == nil {
		return ""
	}
	return s.MCPClient()
}

func (s *Server) isMCPClient(p authn.Principal) bool {
	cli := s.mcpClient()
	return cli != "" && p.ClientID == cli
}

func (s *Server) mcpAdmits(p authn.Principal) bool {
	web := ""
	if s.WebClient != nil {
		web = s.WebClient()
	}
	for _, cli := range []string{s.roomctlClient(), s.mcpClient()} {
		if cli != "" && cli != web && p.ClientID == cli {
			return true
		}
	}
	return false
}

const (
	mcpMetadataPath   = "/.well-known/oauth-protected-resource"
	mcpResourceSuffix = "/mcp"
)

var mcpBaseScopes = []string{"openid", "profile", "email", "offline_access"}

func (s *Server) mcpScopes() []string {
	out := slices.Clone(mcpBaseScopes)
	for _, sc := range s.Scopes {
		if !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	if cmp.Or(s.Preset, config.PresetZITADEL) == config.PresetZITADEL && s.ProjectID != nil {
		if id := s.ProjectID(); id != "" {
			out = append(out, "urn:zitadel:iam:org:project:id:"+id+":aud")
		}
	}
	return out
}

func (s *Server) mcpResource() string {
	return strings.TrimSuffix(s.PublicURL, "/") + mcpResourceSuffix
}

func (s *Server) mcpMetadata(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
		BearerMethods        []string `json:"bearer_methods_supported"`
	}{s.mcpResource(), []string{s.Issuer}, s.mcpScopes(), []string{"header"}})
}

func (s *Server) mcpChallenge() string {
	return `Bearer resource_metadata="` + strings.TrimSuffix(s.PublicURL, "/") + mcpMetadataPath + mcpResourceSuffix +
		`", scope="` + strings.Join(s.mcpScopes(), " ") + `"`
}

type challenged struct {
	http.ResponseWriter
	challenge string
}

func (c *challenged) WriteHeader(code int) {
	if code == http.StatusUnauthorized {
		c.Header().Set("WWW-Authenticate", c.challenge)
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *challenged) Unwrap() http.ResponseWriter { return c.ResponseWriter }

var mcpForwardedHeaders = []string{
	authn.ForwardedAccessHeader,
	"X-Forwarded-User", "X-Forwarded-Email", "X-Forwarded-Groups", "X-Forwarded-Preferred-Username",
	"X-Auth-Request-User", "X-Auth-Request-Email", "X-Auth-Request-Groups", "X-Auth-Request-Preferred-Username",
	"X-Auth-Request-Access-Token",
}

func stripForwarded(r *http.Request) {
	for _, h := range mcpForwardedHeaders {
		r.Header.Del(h)
	}
}

const reasonMCPNoApproval = "mcp_no_approval"

func (s *Server) noMCPApproval(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.mcpClient() != "" {
			if p, err := s.Humans.Authenticate(r); err == nil && s.isMCPClient(p) {
				s.rejected(r.Context(), reasonMCPNoApproval)
				http.Error(w, reasonMCPNoApproval, http.StatusForbidden)
				return
			}
		}
		next(w, r)
	}
}
