// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/factory/codify"
	"github.com/Smana/maku/internal/httpx"
)

// ErrCodifyRefused is returned by CodifyLesson when the factory refuses a codify request.
// It unwraps to ErrRefused with the HTTP status and bounded reason code.
type ErrCodifyRefused struct {
	Status    int
	Reason    string
	Message   string
	Current   int
	Resulting int
}

// Error implements error.
func (e ErrCodifyRefused) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("runrequest: factory refused codify (%d, %s): %s", e.Status, e.Reason, e.Message)
	}
	return fmt.Sprintf("runrequest: factory refused codify (%d): %s", e.Status, e.Reason)
}

// Unwrap returns the underlying ErrRefused value.
func (e ErrCodifyRefused) Unwrap() error {
	return ErrRefused{Status: e.Status, Reason: e.Reason}
}

// CodifyLesson calls POST /v1/lessons/codify with the human caller's own bearer token to open
// or reuse a steering-note pull request for lessonID.
func (f Factory) CodifyLesson(ctx context.Context, accessToken, repository, class, lessonID, text string, meta ...codify.Meta) (codify.Result, error) {
	if accessToken == "" { // never an unauthenticated or asserted request (C4)
		return codify.Result{}, ErrForbidden
	}
	payload := struct {
		Repository  string `json:"repository"`
		Class       string `json:"class"`
		LessonID    string `json:"lessonID"`
		Text        string `json:"text"`
		Source      string `json:"source,omitempty"`
		RecallCount int    `json:"recallCount,omitempty"`
	}{
		Repository: repository,
		Class:      class,
		LessonID:   lessonID,
		Text:       text,
	}
	if len(meta) > 0 {
		payload.Source = meta[0].Source
		payload.RecallCount = meta[0].RecallCount
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return codify.Result{}, fmt.Errorf("runrequest: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/lessons/codify", bytes.NewReader(body))
	if err != nil {
		return codify.Result{}, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	hc, err := f.client()
	if err != nil {
		return codify.Result{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return codify.Result{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return codify.Result{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
		var out codify.Result
		if err := json.Unmarshal(raw, &out); err != nil {
			return codify.Result{}, fmt.Errorf("runrequest: factory answer: %w", err)
		}
		return out, nil
	}
	var refusal struct {
		Error     string `json:"error"`
		Message   string `json:"message"`
		Current   int    `json:"current"`
		Resulting int    `json:"resulting"`
	}
	_ = json.Unmarshal(raw, &refusal)
	reason := "refused"
	if coordinationCode.MatchString(refusal.Error) {
		reason = refusal.Error
	}
	return codify.Result{}, ErrCodifyRefused{
		Status:    resp.StatusCode,
		Reason:    reason,
		Message:   refusal.Message,
		Current:   refusal.Current,
		Resulting: refusal.Resulting,
	}
}
