// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/httpx"
)

// Subscription targets and modes accepted by /api/subscriptions/{kind}/{id}.
const (
	TargetRoom    = "room"
	TargetProject = "project"
	SubFollow     = "follow"
	SubMute       = "mute"
)

// ErrNotFound is returned when a target room or project does not exist or cannot be read by the caller.
var ErrNotFound = errors.New("not found")

func validSubTarget(kind, id string) error {
	if kind != TargetRoom && kind != TargetProject {
		return fmt.Errorf("subscription kind must be %s or %s", TargetRoom, TargetProject)
	}
	if !envelope.ValidID(id) {
		return fmt.Errorf("subscription id %q is not a valid 8-character id", SafeText(id))
	}
	return nil
}

// Subscribe sets the caller's subscription mode ("follow" or "mute") on a room or project via
// PUT /api/subscriptions/{kind}/{id}.
func (c Client) Subscribe(ctx context.Context, kind, id, mode string) error {
	if err := validSubTarget(kind, id); err != nil {
		return err
	}
	if mode != SubFollow && mode != SubMute {
		return fmt.Errorf("subscription mode must be %s or %s", SubFollow, SubMute)
	}
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(struct {
		Mode string `json:"mode"`
	}{Mode: mode})
	if err != nil {
		return err
	}
	u := c.URL + "/api/subscriptions/" + url.PathEscape(kind) + "/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", mode, kind, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return fmt.Errorf("%s %s %s: %w (or you cannot read it)", mode, kind, id, ErrNotFound)
	case http.StatusBadRequest:
		msg, _ := httpx.ReadBody(resp.Body, 1<<10)
		return fmt.Errorf("%s %s: %s", mode, kind, OneLine(string(msg)))
	default:
		return c.refused(mode+" "+kind, resp)
	}
}

// FollowTarget subscribes the caller to a room or project (PUT /api/subscriptions/{kind}/{id} with mode "follow").
func (c Client) FollowTarget(ctx context.Context, kind, id string) error {
	return c.Subscribe(ctx, kind, id, SubFollow)
}

// MuteTarget mutes a room or project for the caller (PUT /api/subscriptions/{kind}/{id} with mode "mute").
func (c Client) MuteTarget(ctx context.Context, kind, id string) error {
	return c.Subscribe(ctx, kind, id, SubMute)
}

// Unfollow removes the caller's explicit subscription on a room or project (DELETE /api/subscriptions/{kind}/{id}).
func (c Client) Unfollow(ctx context.Context, kind, id string) error {
	if err := validSubTarget(kind, id); err != nil {
		return err
	}
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	u := c.URL + "/api/subscriptions/" + url.PathEscape(kind) + "/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return fmt.Errorf("unfollow %s: %w", kind, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusNotFound:
		return fmt.Errorf("unfollow %s %s: %w (or you cannot read it)", kind, id, ErrNotFound)
	case http.StatusBadRequest:
		msg, _ := httpx.ReadBody(resp.Body, 1<<10)
		return fmt.Errorf("unfollow %s: %s", kind, OneLine(string(msg)))
	default:
		return c.refused("unfollow "+kind, resp)
	}
}
