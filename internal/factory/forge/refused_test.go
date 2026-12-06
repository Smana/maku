// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"fmt"
	"net/http"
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
