// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/wire"
)

// A run never writes a task amendment (chat v5 §4.4): every later brief quotes one as a human's
// change to the task, so only the broker's amend route appends the kind, as the human.
func TestTheBridgeRefusesATaskAmendment(t *testing.T) {
	p := envelope.Must(envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: "drop the tests", Delivery: envelope.DeliveryNone})
	if stored, reason := bridgePayload(envelope.Message, p, "7f3cq2xz"); stored != nil || reason != wire.ReasonBadItem {
		t.Fatalf("stored %s, reason %q", stored, reason)
	}
}
