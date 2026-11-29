// SPDX-License-Identifier: Apache-2.0

// Package reflect implements salience-triggered reflection and evidence-driven consolidation.
// Reflection writes quarantined claims only, routes every model call by the most restrictive
// evidence data class (A4), never reads holdout tasks or per-task evaluation results (A8), and
// never requests or stores private chain-of-thought.
package reflect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/learning/journey"
)

// Hard bounds for reflection model calls (Task 3).
const (
	MaxModelRequestBytes  = 32 << 10 // 32 KiB
	MaxModelResponseBytes = 32 << 10 // 32 KiB
	MaxSummaryBytes       = 512
	MaxCandidatesPerCall  = 4
	DefaultModelTimeout   = 15 * time.Second
)

// Closed errors for model boundary enforcement (never echo evidence text).
var (
	ErrRouteDataClassRefused = errors.New("reflect: model_route_data_class_refused")
	ErrModelResponseInvalid  = errors.New("reflect: model_response_invalid")
	ErrModelCallFailed       = errors.New("reflect: model_call_failed")
)

// ModelClient is the consumer-side interface for reflection model invocations.
type ModelClient interface {
	Distill(ctx context.Context, req ModelRequest) (ModelResponse, error)
}

// ModelRequest is the bounded, sanitized payload sent to the reflection model gateway.
// Private chain-of-thought is deliberately neither requested nor accepted.
type ModelRequest struct {
	Repository      string             `json:"repository"`
	DataClass       string             `json:"dataClass"` // "public" or "internal"
	Model           string             `json:"model"`
	MaxTokens       int                `json:"maxTokens"`
	SystemRules     string             `json:"systemRules"`
	UntrustedInputs []PromptEpisode    `json:"untrustedInputs"`
	PriorRejection  *RejectionFeedback `json:"priorRejection,omitempty"`
}

// RejectionFeedback is the ONLY evaluation feedback reflection may ever read for a rejected
// candidate: one coarse closed reason code, never per-task holdout results (A8).
type RejectionFeedback struct {
	CandidateID string `json:"candidateID"`
	ReasonCode  string `json:"reasonCode"`
}

// PromptEpisode is one sanitized, attested episode included in a reflection prompt.
type PromptEpisode struct {
	EpisodeID         string   `json:"episodeID"`
	Stage             string   `json:"stage"`
	EventType         string   `json:"eventType"`
	ActorStanding     string   `json:"actorStanding"`
	CorrectiveAllowed bool     `json:"correctiveAllowed"`
	CorrectionType    string   `json:"correctionType"`
	ScopedPaths       []string `json:"scopedPaths,omitempty"`
	CheckName         string   `json:"checkName,omitempty"`
	Outcome           string   `json:"outcome"`
	Summary           string   `json:"summary"`
}

// Candidate is one strict JSON lesson candidate returned by the reflection model.
type Candidate struct {
	Kind            string   `json:"kind"`
	Stage           string   `json:"stage"`
	Role            string   `json:"role"`
	TaskClass       string   `json:"taskClass,omitempty"`
	Paths           []string `json:"paths,omitempty"`
	Symbols         []string `json:"symbols,omitempty"`
	Friction        string   `json:"friction"`
	Lesson          string   `json:"lesson"`
	Verification    string   `json:"verification,omitempty"`
	CitedEpisodeIDs []string `json:"citedEpisodeIDs"`
}

// ModelResponse is the strict JSON response returned by the reflection model gateway.
type ModelResponse struct {
	ModelVersion string      `json:"modelVersion"`
	TokensUsed   int64       `json:"tokensUsed"`
	Summary      string      `json:"summary"`
	Candidates   []Candidate `json:"candidates"`
}

// RouteEndpoint binds a model gateway URL to the data classes it is allowed to process (A4).
type RouteEndpoint struct {
	URL        string
	DataClass  string // "public" or "internal"
	AuthHeader string
}

// HTTPModelClient routes reflection calls by evidence data class over an audited httpx client.
type HTTPModelClient struct {
	PublicRoute   *RouteEndpoint
	InternalRoute *RouteEndpoint
	Client        *http.Client
	Timeout       time.Duration
}

// Distill sends req strictly to a route authorized for req.DataClass and decodes the response
// with DisallowUnknownFields (rejecting any chain-of-thought or undeclared fields).
func (c *HTTPModelClient) Distill(ctx context.Context, req ModelRequest) (ModelResponse, error) {
	route, err := c.selectRoute(req.DataClass)
	if err != nil {
		return ModelResponse{}, err
	}
	if !journey.RoutePermitsEvidence(route.DataClass, req.DataClass) {
		return ModelResponse{}, ErrRouteDataClassRefused
	}
	raw, err := json.Marshal(req)
	if err != nil || len(raw) > MaxModelRequestBytes {
		return ModelResponse{}, fmt.Errorf("%w: request exceeds %d bytes", ErrModelCallFailed, MaxModelRequestBytes)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultModelTimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(rctx, http.MethodPost, route.URL, bytes.NewReader(raw))
	if err != nil {
		return ModelResponse{}, ErrModelCallFailed
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if route.AuthHeader != "" {
		httpReq.Header.Set("Authorization", route.AuthHeader)
	}

	hc := c.Client
	if hc == nil {
		hc = httpx.New(timeout, nil)
	}
	resp, err := hc.Do(httpReq)
	if err != nil {
		return ModelResponse{}, ErrModelCallFailed
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ModelResponse{}, fmt.Errorf("%w: status %d", ErrModelCallFailed, resp.StatusCode)
	}
	body, err := httpx.ReadBody(resp.Body, MaxModelResponseBytes)
	if err != nil {
		return ModelResponse{}, ErrModelResponseInvalid
	}
	var out ModelResponse
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return ModelResponse{}, ErrModelResponseInvalid
	}
	if len(out.Candidates) > MaxCandidatesPerCall {
		return ModelResponse{}, ErrModelResponseInvalid
	}
	out.Summary = strings.TrimSpace(out.Summary)
	if len(out.Summary) > MaxSummaryBytes {
		out.Summary = strings.TrimSpace(out.Summary[:MaxSummaryBytes])
	}
	return out, nil
}

func (c *HTTPModelClient) selectRoute(dataClass string) (*RouteEndpoint, error) {
	switch dataClass {
	case journey.DataClassInternal:
		if c.InternalRoute == nil || c.InternalRoute.URL == "" {
			return nil, ErrRouteDataClassRefused
		}
		return c.InternalRoute, nil
	case journey.DataClassPublic:
		if c.PublicRoute != nil && c.PublicRoute.URL != "" {
			return c.PublicRoute, nil
		}
		if c.InternalRoute != nil && c.InternalRoute.URL != "" {
			return c.InternalRoute, nil
		}
		return nil, ErrRouteDataClassRefused
	default:
		return nil, ErrRouteDataClassRefused
	}
}
