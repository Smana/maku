// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/go-github/v92/github"
)

func TestRefused(t *testing.T) {
	status := func(code int) error {
		return wrap("read", &github.ErrorResponse{Response: &http.Response{StatusCode: code}, Message: "m"})
	}
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"not found":       {status(http.StatusNotFound), true},
		"gone":            {status(http.StatusGone), true},
		"unprocessable":   {status(http.StatusUnprocessableEntity), true},
		"a permanent":     {fmt.Errorf("x: %w", &PermanentError{Status: 404, Err: errors.New("gone")}), true},
		"a server error":  {status(http.StatusBadGateway), false},
		"forbidden":       {status(http.StatusForbidden), false},
		"a rate limit":    {wrap("read", &github.RateLimitError{Message: "slow down"}), false},
		"a network error": {errors.New("dial tcp: i/o timeout"), false},
		"no error":        {nil, false},
		"a response-less": {&github.ErrorResponse{Message: "m"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Refused(tc.err); got != tc.want {
				t.Fatalf("Refused(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestRateLimited(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"a rate limit":           {wrap("read", &github.RateLimitError{Message: "slow down"}), true},
		"a secondary rate limit": {wrap("read", &github.AbuseRateLimitError{Message: "slow down"}), true},
		"a server error":         {wrap("read", &github.ErrorResponse{Response: &http.Response{StatusCode: 502}}), false},
		"no error":               {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := RateLimited(tc.err); got != tc.want {
				t.Fatalf("RateLimited(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// HTTPStatus reads GitHub's status code back from any of the client's typed errors, wrapped or not;
// 0 for an error that carries none.
func TestHTTPStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"a REST error":           {wrap("read", &github.ErrorResponse{Response: &http.Response{StatusCode: 502}}), 502},
		"a REST 404":             {&github.ErrorResponse{Response: &http.Response{StatusCode: 404}}, 404},
		"a response-less REST":   {&github.ErrorResponse{Message: "m"}, 0},
		"a permanent refusal":    {fmt.Errorf("x: %w", &PermanentError{Status: 410, Err: errors.New("gone")}), 410},
		"a GraphQL status":       {&url.Error{Op: "Post", URL: "https://api.github.com/graphql", Err: &statusError{code: 503}}, 503},
		"a rate limit":           {wrap("read", &github.RateLimitError{Response: &http.Response{StatusCode: 403}}), 403},
		"a secondary rate limit": {wrap("read", &github.AbuseRateLimitError{Response: &http.Response{StatusCode: 429}}), 429},
		"a network error":        {errors.New("dial tcp: i/o timeout"), 0},
		"no error":               {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := HTTPStatus(tc.err); got != tc.want {
				t.Fatalf("HTTPStatus(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}
