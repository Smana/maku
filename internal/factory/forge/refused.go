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
