// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/Smana/maku/internal/httpx"
)

// BrokerError is a structured {code, message} refusal returned by the broker's routes.
type BrokerError struct {
	Status  int
	Code    string
	Message string
}

// Error implements error, returning the broker's sentence sanitized through SafeText.
func (e *BrokerError) Error() string {
	if msg := SafeText(strings.TrimSpace(e.Message)); msg != "" {
		return msg
	}
	if e.Code != "" {
		return fmt.Sprintf("broker: %s (%d)", SafeText(e.Code), e.Status)
	}
	return fmt.Sprintf("broker: HTTP %d", e.Status)
}

func readBrokerError(op string, resp *http.Response) error {
	raw, err := httpx.ReadBody(resp.Body, 16<<10)
	if err != nil {
		return fmt.Errorf("%s: HTTP %d", op, resp.StatusCode)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &body) == nil && (body.Code != "" || body.Message != "") {
		return &BrokerError{Status: resp.StatusCode, Code: body.Code, Message: body.Message}
	}
	return &BrokerError{Status: resp.StatusCode, Message: OneLine(string(raw))}
}

// repositoryRE matches owner/name for a repository.
var repositoryRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// RepositoryFromRemote extracts owner/name from a git remote URL, or "" if it is not one.
func RepositoryFromRemote(remote string) string {
	return repositoryOf(strings.TrimSpace(remote))
}

// repositoryOf is owner/name from a remote URL: https://host/owner/name(.git), ssh://user@host/owner/name
// or user@host:owner/name; "" for a local path or anything else.
func repositoryOf(remote string) string {
	var path string
	switch {
	case strings.Contains(remote, "://"):
		_, rest, _ := strings.Cut(remote, "://")
		_, path, _ = strings.Cut(rest, "/")
	case strings.Contains(remote, ":") && !strings.HasPrefix(remote, "/"):
		_, path, _ = strings.Cut(remote, ":")
	default:
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return ""
	}
	repo := parts[len(parts)-2] + "/" + parts[len(parts)-1]
	if !repositoryRE.MatchString(repo) {
		return ""
	}
	return repo
}
