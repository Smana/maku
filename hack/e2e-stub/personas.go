// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"slices"
	"strings"
)

const defaultPersonaName = "dev"

// Persona describes one test human's OIDC claims and GitHub collaborator permissions in e2e-stub.
type Persona struct {
	Sub         string   `json:"sub"`
	Email       string   `json:"email"`
	Groups      []string `json:"groups"`
	GitHubID    int64    `json:"githubId"`
	GitHubLogin string   `json:"githubLogin"`
	Permission  string   `json:"permission"`
	Maintainer  bool     `json:"maintainer"`
}

func (p Persona) clone() Persona {
	p.Groups = slices.Clone(p.Groups)
	return p
}

func defaultPersonas() map[string]Persona {
	return map[string]Persona{
		"dev": {
			Sub:         "dev",
			Email:       "dev@e2e.test",
			Groups:      []string{"agents-admin"},
			GitHubID:    123,
			GitHubLogin: "dev",
			Permission:  "write",
			Maintainer:  true,
		},
		"alice": {
			Sub:         "alice",
			Email:       "alice@e2e.test",
			Groups:      []string{"agents-admin"},
			GitHubID:    1001,
			GitHubLogin: "alice",
			Permission:  "admin",
			Maintainer:  true,
		},
		"bob": {
			Sub:         "bob",
			Email:       "bob@e2e.test",
			Groups:      []string{"agents-member"},
			GitHubID:    1002,
			GitHubLogin: "bob",
			Permission:  "write",
			Maintainer:  true,
		},
		"carol": {
			Sub:         "carol",
			Email:       "carol@e2e.test",
			Groups:      []string{"agents-member"},
			GitHubID:    1003,
			GitHubLogin: "carol",
			Permission:  "read",
			Maintainer:  false,
		},
	}
}

// SetPersona registers or overrides a test persona keyed by its lowercased subject.
func (s *Stub) SetPersona(p Persona) {
	s.personasMu.Lock()
	defer s.personasMu.Unlock()
	if s.personas == nil {
		s.personas = defaultPersonas()
	}
	s.personas[strings.ToLower(p.Sub)] = p.clone()
}

func (s *Stub) personaByName(name string) (Persona, bool) {
	s.personasMu.RLock()
	defer s.personasMu.RUnlock()
	p, ok := s.personas[strings.ToLower(name)]
	if !ok {
		return Persona{}, false
	}
	return p.clone(), true
}

func (s *Stub) personaOrDefault(name string) (Persona, bool) {
	if name == "" {
		return s.personaByName(defaultPersonaName)
	}
	return s.personaByName(name)
}

func (s *Stub) personaByGitHubID(id int64) (Persona, bool) {
	s.personasMu.RLock()
	defer s.personasMu.RUnlock()
	for _, p := range s.personas {
		if p.GitHubID == id {
			return p.clone(), true
		}
	}
	return Persona{}, false
}

func (s *Stub) personaByGitHubLogin(login string) (Persona, bool) {
	s.personasMu.RLock()
	defer s.personasMu.RUnlock()
	for _, p := range s.personas {
		if strings.EqualFold(p.GitHubLogin, login) {
			return p.clone(), true
		}
	}
	return Persona{}, false
}

func (s *Stub) listPersonas(w http.ResponseWriter, _ *http.Request) {
	s.personasMu.RLock()
	out := make(map[string]Persona, len(s.personas))
	for k, p := range s.personas {
		out[k] = p.clone()
	}
	s.personasMu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}
