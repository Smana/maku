// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/capwire"
)

const (
	capEnrollRoute  = "/v1/capabilities/enroll"
	capProposeRoute = "/v1/capabilities/propose"
	capGetRoute     = "/v1/capabilities/get"
	capMoveRoute    = "/v1/capabilities/move"
	capOpenRoute    = "/v1/capabilities/open"
	capByRoomRoute  = "/v1/capabilities/by-room"
	capReleaseRoute = "/v1/capabilities/release"
	maxCapReply     = 4 << 20
)

// EnrollCapability registers a versioned capability's ScopeDigest tombstone with the broker ledger.
func (c *Client) EnrollCapability(ctx context.Context, bindingID, scopeDigest string) error {
	in := struct {
		BindingID   string `json:"bindingID"`
		ScopeDigest string `json:"scopeDigest"`
	}{BindingID: bindingID, ScopeDigest: scopeDigest}
	var out struct {
		OK bool `json:"ok"`
	}
	return c.do(ctx, http.MethodPost, capEnrollRoute, "", "", in, maxReplyOverhead+256, &out)
}

// ProposeCapability persists a resolved capability Grant in the broker ledger.
func (c *Client) ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	var out capwire.Receipt
	if err := c.do(ctx, http.MethodPost, capProposeRoute, "", "", p, maxReplyOverhead+4096, &out); err != nil {
		return capwire.Receipt{}, err
	}
	return out, nil
}

// Capability fetches one capability grant record and its operations by opaque grant ID.
func (c *Client) Capability(ctx context.Context, id string) (capwire.Record, error) {
	in := struct {
		ID string `json:"id"`
	}{ID: id}
	var out capwire.Record
	if err := c.do(ctx, http.MethodPost, capGetRoute, "", "", in, maxCapReply, &out); err != nil {
		return capwire.Record{}, err
	}
	return out, nil
}

// MoveCapability applies one atomic state transition (approve, deny, reserve, complete, unknown,
// reconcile, hold, revoke, expire) to a grant or operation.
func (c *Client) MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error) {
	var out capwire.Receipt
	if err := c.do(ctx, http.MethodPost, capMoveRoute, "", "", m, maxReplyOverhead+4096, &out); err != nil {
		return capwire.Receipt{}, err
	}
	return out, nil
}

// OpenCapabilities pages non-settled capability grants in stable grant ID order.
func (c *Client) OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error) {
	if limit <= 0 || limit > 100 {
		return nil, fmt.Errorf("rooms: open capabilities limit %d must be in 1..100", limit)
	}
	in := struct {
		After string `json:"after"`
		Limit int    `json:"limit"`
	}{After: after, Limit: limit}
	var out struct {
		Records []capwire.Record `json:"records"`
	}
	if err := c.do(ctx, http.MethodPost, capOpenRoute, "", "", in, maxCapReply, &out); err != nil {
		return nil, err
	}
	return out.Records, nil
}

// CapabilitiesByRoom lists capability grants recorded for roomID (newest first).
func (c *Client) CapabilitiesByRoom(ctx context.Context, roomID string, limit int) ([]capwire.Record, error) {
	if limit <= 0 || limit > 100 {
		return nil, fmt.Errorf("rooms: room capabilities limit %d must be in 1..100", limit)
	}
	in := struct {
		Room  string `json:"room"`
		Limit int    `json:"limit"`
	}{Room: roomID, Limit: limit}
	var out struct {
		Records []capwire.Record `json:"records"`
	}
	if err := c.do(ctx, http.MethodPost, capByRoomRoute, "", "", in, maxCapReply, &out); err != nil {
		return nil, err
	}
	return out.Records, nil
}

// ReleaseCapability forwards the provider's exact raw findingBytes unchanged to the broker for
// independent schema/digest validation and atomic publication into the room log.
func (c *Client) ReleaseCapability(ctx context.Context, m capwire.Move, findingBytes []byte) (capwire.Receipt, error) {
	in := struct {
		Move         capwire.Move `json:"move"`
		FindingBytes []byte       `json:"findingBytes"`
	}{Move: m, FindingBytes: findingBytes}
	var out capwire.Receipt
	if err := c.do(ctx, http.MethodPost, capReleaseRoute, "", "", in, maxReplyOverhead+4096, &out); err != nil {
		return capwire.Receipt{}, err
	}
	return out, nil
}
