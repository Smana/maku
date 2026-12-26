// SPDX-License-Identifier: Apache-2.0

package wire

// WebhookSubscriber is one of the broker's webhooks[] entries as GET /v1/webhooks lists it to the
// factory: who is told of which events, for which repositories. Its URL and secret stay in the broker.
type WebhookSubscriber struct {
	Name         string   `json:"name"`
	Events       []string `json:"events"`
	Repositories []string `json:"repositories"`
}
