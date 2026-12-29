// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

// AdviceFixRequest asks the factory to open an anonymous recurring-pain repository fix (R11).
// It carries only the repository, built-in fix id, how many tasks were affected and the latest of
// them — never who was asked, answered, or clicked Send.
type AdviceFixRequest struct {
	Repository string   `json:"repository"`
	FixID      string   `json:"fixId"`
	TaskCount  int      `json:"taskCount"`
	RoomIDs    []string `json:"roomIds"`
}

// AdviceFixResult is the factory's response after opening an anonymous rule PR or issue. URL is empty
// when the rule is already in the repository's guidance file: nothing was sent.
type AdviceFixResult struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
	Status string `json:"status,omitempty"`
}

// What became of a sent fix. An issue closed as completed is done, like a merged pull request.
const (
	AdviceFixOpen   = "open"
	AdviceFixDone   = "done"
	AdviceFixClosed = "closed"
)

// AdviceFixState is what became of a sent fix on GitHub, and since when.
type AdviceFixState struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

// SendAdviceFix calls POST /v1/advice/fixes with the caller's token (or the broker's system token
// under human.mode local).
func (f Factory) SendAdviceFix(ctx context.Context, accessToken string, in AdviceFixRequest) (AdviceFixResult, error) {
	if accessToken == "" {
		return AdviceFixResult{}, ErrForbidden
	}
	body, err := json.Marshal(in)
	if err != nil {
		return AdviceFixResult{}, fmt.Errorf("runrequest: %w", err)
	}
	var out AdviceFixResult
	err = f.adviceFix(ctx, accessToken, http.MethodPost, "/v1/advice/fixes", bytes.NewReader(body), &out)
	return out, err
}

// AdviceFixState calls GET /v1/advice/fixes/state for the pull request or issue number a fix of kind
// opened in repository, with SendAdviceFix's token.
func (f Factory) AdviceFixState(ctx context.Context, accessToken, repository, kind string, number int) (AdviceFixState, error) {
	if accessToken == "" {
		return AdviceFixState{}, ErrForbidden
	}
	q := url.Values{"repository": {repository}, "kind": {kind}, "number": {strconv.Itoa(number)}}
	var out AdviceFixState
	err := f.adviceFix(ctx, accessToken, http.MethodGet, "/v1/advice/fixes/state?"+q.Encode(), http.NoBody, &out)
	return out, err
}

// adviceFix sends one request to the factory's fixes routes and decodes its answer into out, or its
// refusal into a *RuleRefusedError.
func (f Factory) adviceFix(ctx context.Context, accessToken, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, body)
	if err != nil {
		return fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	hc, err := f.client()
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("runrequest: factory answer: %w", err)
		}
		return nil
	}
	var refusal struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &refusal)
	reason := ""
	if coordinationCode.MatchString(refusal.Error) {
		reason = refusal.Error
	}
	return &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
}
