// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/redact"
)

const maxRepoJSONBody = 16 << 10

type repoError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeRepoError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(repoError{Code: code, Message: message})
}

func (s *Server) repoRateLimit(w http.ResponseWriter, r *http.Request, p authn.Principal) bool {
	if s.take(&s.readLimits, p.ID) {
		return true
	}
	s.rejected(r.Context(), rejectRateLimited)
	writeRepoError(w, http.StatusTooManyRequests, "rate_limited", "You are sending requests too quickly; wait a moment and try again.")
	return false
}

func (s *Server) redactor() *redact.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	if s.Actor != nil {
		if r, ok := s.Actor.Redactor.(*redact.Redactor); ok {
			return r
		}
	}
	return nil
}

func decodeRepoJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRepoJSONBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil && dec.More() {
		err = errors.New("trailing JSON tokens")
	}
	if err == nil {
		return true
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeRepoError(w, http.StatusRequestEntityTooLarge, "body_too_large", "The request body is over 16 KiB; shorten it and try again.")
		return false
	}
	writeRepoError(w, http.StatusBadRequest, "bad_request", "Send a valid JSON body with the expected fields.")
	return false
}
