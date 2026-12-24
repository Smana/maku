// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/httpx"
)

// CapabilityAPIError carries the factory's HTTP status and bounded refusal code.
type CapabilityAPIError struct {
	Status int
	Reason string
}

func (e *CapabilityAPIError) Error() string {
	return fmt.Sprintf("capability: factory returned %d (%s)", e.Status, e.Reason)
}

// Capability forwards a verified human browser capability action for task to the factory over TLS.
func (f Factory) Capability(ctx context.Context, accessToken, task string, a capwire.Action) (capwire.View, error) {
	if accessToken == "" {
		return capwire.View{}, ErrForbidden
	}
	client, err := f.HTTPClient()
	if err != nil {
		return capwire.View{}, err
	}
	if a.Kind == capwire.ActionRequest || a.Kind == capwire.ActionApprove {
		c := *client
		c.Timeout = 6 * time.Minute
		client = &c
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return capwire.View{}, fmt.Errorf("runrequest: marshal capability action: %w", err)
	}
	endpoint := strings.TrimRight(f.URL, "/") + "/v1/tasks/" + url.PathEscape(task) + "/capabilities"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return capwire.View{}, fmt.Errorf("runrequest: capability request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return capwire.View{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := httpx.ReadBody(resp.Body, 256<<10)
	if err != nil {
		return capwire.View{}, err
	}
	if resp.StatusCode != http.StatusOK {
		var ref struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &ref)
		return capwire.View{}, &CapabilityAPIError{Status: resp.StatusCode, Reason: ref.Error}
	}
	var out capwire.View
	if err := json.Unmarshal(body, &out); err != nil {
		return capwire.View{}, fmt.Errorf("runrequest: decode capability view: %w", err)
	}
	return out, nil
}

// PendingCapabilities fetches pending capability approvals eligible for the caller from the factory.
func (f Factory) PendingCapabilities(ctx context.Context, accessToken string) ([]capwire.PendingReview, error) {
	if accessToken == "" {
		return nil, errors.New("runrequest: missing token")
	}
	client, err := f.HTTPClient()
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(f.URL, "/") + "/v1/capabilities/pending"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := httpx.ReadBody(resp.Body, 256<<10)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("runrequest: pending capabilities HTTP %d", resp.StatusCode)
	}
	var out struct {
		Items []capwire.PendingReview `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}
