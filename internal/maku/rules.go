// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/httpx"
)

// RuleResult is POST /api/rules's answer: the sentence to print, and its pull request.
type RuleResult struct {
	Status  string   `json:"status"`
	File    string   `json:"file"`
	Text    string   `json:"text"`
	Number  int      `json:"number,omitempty"`
	URL     string   `json:"url,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Message string   `json:"message"`
	raw     json.RawMessage
}

// Raw returns the broker's JSON response unchanged for --json output.
func (r RuleResult) Raw() json.RawMessage { return r.raw }

// ProposeRule proposes text as a rule of repository's AGENTS.md, in a pull request.
func (c Client) ProposeRule(ctx context.Context, repository, text string) (RuleResult, error) {
	const op = "teach"
	var out RuleResult
	if !ValidRepository(repository) {
		return out, fmt.Errorf("%s: invalid repository %q (expected owner/name)", op, SafeText(repository))
	}
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(map[string]string{"repository": repository, "text": text})
	if err != nil {
		return out, fmt.Errorf("%s: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/rules", bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("%s: %w", op, err)
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, readBrokerError(op, resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("%s: %w", op, err)
	}
	trimmed := bytes.TrimSpace(raw)
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return out, fmt.Errorf("%s: %w", op, err)
	}
	out.raw = trimmed
	return out, nil
}
