// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Smana/maku/internal/httpx"
	lclient "github.com/Smana/maku/internal/learning/client"
)

// LearningList calls GET /api/learning with bounded filters, returning the same response as Web.
func (c Client) LearningList(ctx context.Context, repo, status, stage, scope string) (lclient.HomeResponse, error) {
	var out lclient.HomeResponse
	qs := url.Values{}
	if repo != "" {
		qs.Set("repo", repo)
	}
	if status != "" {
		qs.Set("status", status)
	}
	if stage != "" {
		qs.Set("stage", stage)
	}
	if scope != "" {
		qs.Set("scope", scope)
	}
	path := "/api/learning"
	if enc := qs.Encode(); enc != "" {
		path += "?" + enc
	}
	if err := c.learningGet(ctx, path, &out); err != nil {
		return out, fmt.Errorf("learning list: %w", err)
	}
	return out, nil
}

// LearningExplain calls GET /api/learning/lessons/{id}?repo=... returning identical evidence IDs.
func (c Client) LearningExplain(ctx context.Context, repo, lessonID string) (lclient.ExplainResponse, error) {
	var out lclient.ExplainResponse
	path := "/api/learning/lessons/" + url.PathEscape(lessonID) + "?repo=" + url.QueryEscape(repo)
	if err := c.learningGet(ctx, path, &out); err != nil {
		return out, fmt.Errorf("learning explain: %w", err)
	}
	return out, nil
}

// LearningSearch filters repository lessons locally on bounded query text without printing secrets
// or raw transcripts.
func (c Client) LearningSearch(ctx context.Context, repo, query string) (lclient.HomeResponse, error) {
	res, err := c.LearningList(ctx, repo, "", "", "repository")
	if err != nil {
		return res, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return res, nil
	}
	filtered := res.Claims[:0]
	for _, cl := range res.Claims {
		if strings.Contains(strings.ToLower(cl.Lesson), q) ||
			strings.Contains(strings.ToLower(cl.Friction), q) ||
			strings.Contains(strings.ToLower(cl.Kind), q) {
			filtered = append(filtered, cl)
		}
	}
	res.Claims = filtered
	return res, nil
}

// LearningAct posts a closed learning action to POST /api/learning/actions.
func (c Client) LearningAct(ctx context.Context, req lclient.HumanActionRequest) (lclient.HumanActionResponse, error) {
	var out lclient.HumanActionResponse
	rawBody, err := json.Marshal(req)
	if err != nil {
		return out, fmt.Errorf("learning act: %w", err)
	}
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/learning/actions", bytes.NewReader(rawBody))
	if err != nil {
		return out, fmt.Errorf("learning act: %w", err)
	}
	httpReq.Header = h
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(httpReq)
	if err != nil {
		return out, fmt.Errorf("learning act: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning act: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("learning act: broker returned %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("learning act: decode: %w", err)
	}
	return out, nil
}

func (c Client) learningGet(ctx context.Context, path string, out any) error {
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+path, nil)
	if err != nil {
		return err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("broker returned %d", resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}
