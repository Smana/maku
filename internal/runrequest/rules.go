// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/factory/rulebook"
	"github.com/Smana/maku/internal/httpx"
)

// RuleRequest is one rule as the broker sends it to the factory. RoomID and Seq name the message it
// was taught on, Ref the task's issue; each may be zero.
type RuleRequest struct {
	Repository string `json:"repository"`
	Text       string `json:"text"`
	RoomID     string `json:"roomID,omitempty"`
	Seq        int64  `json:"seq,omitempty"`
	Ref        int    `json:"ref,omitempty"`
}

// RuleRefusedError is the factory's answer to a rule it did not propose: Message is one sentence for
// the person, empty when the factory gave none.
type RuleRefusedError struct {
	Status  int
	Reason  string
	Message string
}

// Error implements error.
func (e *RuleRefusedError) Error() string {
	return fmt.Sprintf("runrequest: factory refused the rule (%d, %s)", e.Status, e.Reason)
}

// ProposeRule calls POST /v1/rules with the person's own token.
func (f Factory) ProposeRule(ctx context.Context, accessToken string, in RuleRequest) (rulebook.Result, error) {
	if accessToken == "" { // never an unauthenticated or asserted request (C4)
		return rulebook.Result{}, ErrForbidden
	}
	body, err := json.Marshal(in)
	if err != nil {
		return rulebook.Result{}, fmt.Errorf("runrequest: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/rules", bytes.NewReader(body))
	if err != nil {
		return rulebook.Result{}, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	hc, err := f.client()
	if err != nil {
		return rulebook.Result{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return rulebook.Result{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return rulebook.Result{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		var out rulebook.Result
		if err := json.Unmarshal(raw, &out); err != nil {
			return rulebook.Result{}, fmt.Errorf("runrequest: factory answer: %w", err)
		}
		return out, nil
	}
	var refusal struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &refusal)
	reason := "refused"
	if coordinationCode.MatchString(refusal.Error) {
		reason = refusal.Error
	}
	return rulebook.Result{}, &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
}
