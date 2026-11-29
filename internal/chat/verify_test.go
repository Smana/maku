// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"testing"
)

// The broker answers a url_verification {"ok":true} with no workspace (the challenge names no team):
// that is a verified event, not a refusal, or no Events API install could pass Slack's URL check.
func TestBrokerClient_VerifyWithoutWorkspace(t *testing.T) {
	rs := newRouteServer(t, `{"ok":true}`)
	ws, err := rs.broker(t).Verify(context.Background(), RawProof{Body: []byte(`{"type":"url_verification","challenge":"c"}`)})
	if err != nil || ws != "" {
		t.Fatalf("Verify = %q, %v; want a verified event with no workspace", ws, err)
	}
}
