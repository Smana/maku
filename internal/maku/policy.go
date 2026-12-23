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
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/policyview"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/runrequest"
)

// PolicyRecent lists a repository's recent per-policy decisions through the broker.
func (c Client) PolicyRecent(ctx context.Context, repository, since string) (policyview.Recent, error) {
	var out policyview.Recent
	path := "/api/policy/repositories/" + policyRepositoryPath(repository) + "/decisions"
	if since != "" {
		path += "?" + url.Values{"since": {since}}.Encode()
	}
	return out, c.policyGet(ctx, path, &out)
}

// PolicyTimeline explains one pull request's decision timeline through the broker.
func (c Client) PolicyTimeline(ctx context.Context, repository string, pr int) (policyview.Timeline, error) {
	var out policyview.Timeline
	path := fmt.Sprintf("/api/policy/repositories/%s/decisions/%d", policyRepositoryPath(repository), pr)
	return out, c.policyGet(ctx, path, &out)
}

// PolicyRepository is a repository's policy report through the broker: each policy's mode,
// evidence and sentence.
func (c Client) PolicyRepository(ctx context.Context, repository string) (evidence.Report, error) {
	page, err := c.PolicyRepositoryPage(ctx, repository)
	return page.Report, err
}

// RepositoryPage is what the broker answers for one repository's policies, as the class card reads
// it: the report, the broker's promotion records and the exceptions asked for its policies.
type RepositoryPage struct {
	Report     evidence.Report   `json:"report"`
	Promotions []PromotionRecord `json:"promotions"`
	Exceptions []Exception       `json:"exceptions"`
}

// Exception is an operator's lowered minimum for one policy, as the broker records it.
type Exception struct {
	ID        string     `json:"id"`
	Class     string     `json:"class"`
	Minimum   int        `json:"minimum"`
	State     string     `json:"state"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// PolicyRepositoryPage is one repository's policy page through the broker: the report with the
// promotion records and exceptions the class card reads beside it.
func (c Client) PolicyRepositoryPage(ctx context.Context, repository string) (RepositoryPage, error) {
	var out RepositoryPage
	err := c.policyGet(ctx, "/api/policy/repositories/"+policyRepositoryPath(repository), &out)
	return out, err
}

// PolicyBacktest replays an edited policy file through the broker.
func (c Client) PolicyBacktest(ctx context.Context, repository, file, since string) (policyview.Backtest, error) {
	var out policyview.Backtest
	path := "/api/policy/repositories/" + policyRepositoryPath(repository) + "/backtest"
	body, err := json.Marshal(map[string]any{"kind": "file", "file": file, "since": since})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, path, body, &out)
}

// PolicyBacktestBindings replays a binding set through the broker.
func (c Client) PolicyBacktestBindings(ctx context.Context, repository string, bindings []config.Binding, since string) (policyview.Backtest, error) {
	var out policyview.Backtest
	path := "/api/policy/repositories/" + policyRepositoryPath(repository) + "/backtest"
	body, err := json.Marshal(map[string]any{"kind": "binding", "bindings": bindings, "since": since})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, path, body, &out)
}

// PromotionReply is the broker's answer to a promotion request: its record, the one-line change,
// the command when the factory opened nothing, and, for a repository-held policy, the kind of
// promotion (raise or lift) and the commit maku recognises.
type PromotionReply struct {
	Promotion PromotionRecord   `json:"promotion"`
	Proposal  evidence.Proposal `json:"proposal"`
	Command   string            `json:"command,omitempty"`
	Kind      string            `json:"kind,omitempty"`
	Head      string            `json:"head,omitempty"`
}

// PromotionRecord is the broker's record of a promotion request, as the reply carries it.
type PromotionRecord struct {
	ID             string `json:"id"`
	Class          string `json:"class,omitempty"`
	State          string `json:"state"`
	PullRequest    int    `json:"pullRequest,omitempty"`
	PullRequestURL string `json:"pullRequestURL,omitempty"`
	Branch         string `json:"branch,omitempty"`
}

// PolicyPromote requests a policy's promotion through the broker, which answers 201 Created (200
// for a record it already holds). A non-empty exceptionID asks it under that approved exception's
// minimum.
func (c Client) PolicyPromote(ctx context.Context, repository, class, exceptionID string) (PromotionReply, error) {
	var out PromotionReply
	body, err := json.Marshal(struct {
		Repository  string `json:"repository"`
		Class       string `json:"class"`
		ExceptionID string `json:"exceptionId,omitempty"`
	}{repository, class, exceptionID})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, "/api/policy/promotions", body, &out)
}

// PolicyDrill opens a labelled rollback-drill revert through the broker.
func (c Client) PolicyDrill(ctx context.Context, repository string, number int) (runrequest.PolicyDrillResult, error) {
	var out runrequest.PolicyDrillResult
	path := "/api/policy/repositories/" + policyRepositoryPath(repository) + "/drill"
	body, err := json.Marshal(map[string]any{"pullRequest": number})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, path, body, &out)
}

// PolicyWrong records a maintainer's wrong call on a merge through the broker.
func (c Client) PolicyWrong(ctx context.Context, repository string, number int, reason string) (runrequest.PolicyWrongResult, error) {
	var out runrequest.PolicyWrongResult
	body, err := json.Marshal(map[string]any{"pullRequest": number, "reason": reason})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, "/api/policy/repositories/"+policyRepositoryPath(repository)+"/wrong", body, &out)
}

func policyRepositoryPath(repository string) string {
	parts := strings.Split(repository, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (c Client) policyGet(ctx context.Context, path string, out any) error {
	return c.policyDo(ctx, http.MethodGet, path, nil, out)
}

func (c Client) policyPost(ctx context.Context, path string, body []byte, out any) error {
	return c.policyDo(ctx, http.MethodPost, path, body, out)
}

func (c Client) policyDo(ctx context.Context, method, path string, body []byte, out any) error {
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header = h
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HC.Do(req)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return c.refused("policy", resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxFrame)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("policy: decode: %w", err)
	}
	return nil
}
