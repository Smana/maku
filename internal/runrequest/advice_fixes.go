// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/httpx"
)

// AdviceFixRequest asks the factory to open an anonymous recurring-pain repository fix (R11).
// It carries only the repository, built-in fix id, affected task count, room ids, and optional
// unhelpful rule texts to replace first (R12) — never who was asked, answered, or clicked Send.
type AdviceFixRequest struct {
	Repository   string   `json:"repository"`
	FixID        string   `json:"fixId"`
	TaskCount    int      `json:"taskCount"`
	RoomIDs      []string `json:"roomIds"`
	ReplaceFirst []string `json:"replaceFirst,omitempty"`
}

// AdviceFixResult is the factory's response after opening an anonymous rule PR or issue.
type AdviceFixResult struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
	Status string `json:"status,omitempty"`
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/advice/fixes", bytes.NewReader(body))
	if err != nil {
		return AdviceFixResult{}, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	hc, err := f.client()
	if err != nil {
		return AdviceFixResult{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return AdviceFixResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return AdviceFixResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		var out AdviceFixResult
		if err := json.Unmarshal(raw, &out); err != nil {
			return AdviceFixResult{}, fmt.Errorf("runrequest: factory answer: %w", err)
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
	return AdviceFixResult{}, &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
}
