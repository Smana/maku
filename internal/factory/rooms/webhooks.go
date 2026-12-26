// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/wire"
)

const (
	webhooksRoute    = "/v1/webhooks"
	maxWebhooksReply = 256 << 10
)

// WebhookSubscribers lists the broker's webhook subscribers, for the verification preflight
// (maku#886). An older broker is ErrNoRoute; an answer with no list is an error, never "none".
func (c *Client) WebhookSubscribers(ctx context.Context) ([]wire.WebhookSubscriber, error) {
	var out struct {
		Subscribers []wire.WebhookSubscriber `json:"subscribers"`
	}
	if err := c.call(ctx, http.MethodGet, webhooksRoute, webhooksRoute, "", "", nil, maxWebhooksReply, &out); err != nil {
		return nil, err
	}
	if out.Subscribers == nil {
		return nil, errors.New("rooms: the broker's webhook answer holds no list")
	}
	return out.Subscribers, nil
}
