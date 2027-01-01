// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/ghidentity"
)

// maxCallerBody bounds the body decodeStrict reads.
const maxCallerBody = 72 << 10

// caller authenticates and applies the stop object, as every intake does.
func (s *Server) caller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return p, false
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return p, false
	}
	if s.Stopped != nil && s.Stopped(r.Context()) {
		refuse(w, http.StatusServiceUnavailable, "kill_switch")
		return p, false
	}
	return p, true
}

// decodeStrict reads one JSON body, refusing an unknown field or more than maxCallerBody bytes.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCallerBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		refuse(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

// linkedLogin is a human's GitHub login through their ZITADEL link, resolved on repository's
// connection: never a login the caller sent.
func (s *Server) linkedLogin(ctx context.Context, p authn.Principal, repository string) (string, int, string) {
	if p.Sub == "" || s.Logins == nil {
		return "", http.StatusForbidden, "not_linked"
	}
	login, err := s.Logins.Login(ctx, p.Sub, repository)
	switch {
	case errors.Is(err, ghidentity.ErrInactive):
		return "", http.StatusForbidden, "not_linked"
	case err != nil:
		s.logLink(ctx, "the caller's GitHub login is unreadable", err)
		return "", http.StatusServiceUnavailable, reasonLinkUnverified
	case login == "":
		return "", http.StatusForbidden, "not_linked"
	}
	return login, 0, ""
}
