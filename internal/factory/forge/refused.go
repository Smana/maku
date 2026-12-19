// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"net/http"

	"github.com/google/go-github/v92/github"
)

// Refused is whether err is GitHub refusing a read in a way a retry repeats: not found (404), gone
// (410), unprocessable (422, a ref that names nothing), or a *PermanentError. A server error, a
// rate limit, a 403 or a network failure is not: it may pass.
func Refused(err error) bool {
	var pe *PermanentError
	if errors.As(err, &pe) {
		return true
	}
	var er *github.ErrorResponse
	if !errors.As(err, &er) || er.Response == nil {
		return false
	}
	switch er.Response.StatusCode {
	case http.StatusNotFound, http.StatusGone, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// RateLimited is whether err is GitHub's rate limit, primary or secondary: it resets in minutes, so
// a retry within seconds gets the same answer.
func RateLimited(err error) bool {
	var rl *github.RateLimitError
	var ab *github.AbuseRateLimitError
	return errors.As(err, &rl) || errors.As(err, &ab)
}

// HTTPStatus is the status code GitHub answered, read back from the client's typed errors through
// any wrapping: a *PermanentError, a REST *github.ErrorResponse or rate-limit error, or a GraphQL
// status. It is 0 for an error that carries none (a network failure, a timeout, nil). Only the
// code is read, never a message, so a caller may log it.
func HTTPStatus(err error) int {
	var (
		pe  *PermanentError
		er  *github.ErrorResponse
		rl  *github.RateLimitError
		ab  *github.AbuseRateLimitError
		gql *statusError
	)
	switch {
	case err == nil:
		return 0
	case errors.As(err, &pe):
		return pe.Status
	case errors.As(err, &rl):
		return responseStatus(rl.Response)
	case errors.As(err, &ab):
		return responseStatus(ab.Response)
	case errors.As(err, &er):
		return responseStatus(er.Response)
	case errors.As(err, &gql):
		return gql.code
	}
	return 0
}

func responseStatus(r *http.Response) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}
