// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"time"
)

// The states of the caller's GitHub link on GET /api/me: a closed list.
const (
	meGitHubOff     = "off"  // the broker serves no /link/github
	meGitHubNone    = "none" // no link
	meGitHubLinked  = "linked"
	meGitHubUnknown = "unknown" // the store did not answer
)

type meResponse struct {
	Principal string   `json:"principal"`
	GitHub    meGitHub `json:"github"`
}

type meGitHub struct {
	State    string     `json:"state"`
	Login    string     `json:"login,omitempty"`
	LinkedAt *time.Time `json:"linkedAt,omitempty"`
}

// me is GET /api/me: the caller's own principal and GitHub link. It takes no parameter, so nobody
// reads another account's.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	out := meResponse{Principal: p.ID, GitHub: meGitHub{State: meGitHubOff}}
	if s.GitHubLink != nil {
		switch l, found, err := s.GitHubLink.Store.GitHubLinkOf(r.Context(), p.Sub); {
		case err != nil:
			s.log().Warn("github link unreadable", "err", err)
			out.GitHub.State = meGitHubUnknown
		case found:
			out.GitHub = meGitHub{State: meGitHubLinked, Login: l.Login, LinkedAt: &l.LinkedAt}
		default:
			out.GitHub.State = meGitHubNone
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}
