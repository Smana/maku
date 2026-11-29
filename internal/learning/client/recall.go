// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

	"github.com/Smana/maku/internal/learning/api"
	"github.com/Smana/maku/internal/learning/recall"
)

// CompileRecall calls POST /v1/learning/recall:compile on maku-learning.
func (c *Client) CompileRecall(ctx context.Context, req api.CompileRecallRequest) (recall.Manifest, error) {
	var out recall.Manifest
	if err := c.postJSON(ctx, "/v1/learning/recall:compile", req, &out); err != nil {
		return recall.Manifest{}, err
	}
	return out, nil
}

// ResolveRecall calls POST /v1/learning/recall:resolve for one stage within a pinned manifest.
func (c *Client) ResolveRecall(ctx context.Context, req api.ResolveRecallRequest) (api.ResolveRecallResponse, error) {
	var out api.ResolveRecallResponse
	if err := c.postJSON(ctx, "/v1/learning/recall:resolve", req, &out); err != nil {
		return api.ResolveRecallResponse{}, err
	}
	return out, nil
}

// SearchRecall calls POST /v1/learning/recall:search within a pinned manifest.
func (c *Client) SearchRecall(ctx context.Context, req api.SearchRecallRequest) (api.ResolveRecallResponse, error) {
	var out api.ResolveRecallResponse
	if err := c.postJSON(ctx, "/v1/learning/recall:search", req, &out); err != nil {
		return api.ResolveRecallResponse{}, err
	}
	return out, nil
}
