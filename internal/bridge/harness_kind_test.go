// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"testing"

	"github.com/Smana/maku/internal/harness"
)

// The bridge speaks to every listed harness, for a pod's run and for an actor's, and to nothing else.
func TestAnAdapterForEveryHarness(t *testing.T) {
	for _, name := range harness.Names() {
		t.Run(name, func(t *testing.T) {
			if _, err := NewHarnessForKind(name, "http://127.0.0.1:8000", "c"); err != nil {
				t.Error(err)
			}
			if _, err := defaultActorHarness(LiveActor{Harness: name, ConversationID: "c"}, nil, nil); err != nil {
				t.Error(err)
			}
		})
	}
	if _, err := NewHarnessForKind("stranger", "http://127.0.0.1:8000", "c"); err == nil {
		t.Error("an unlisted harness has an adapter")
	}
	if _, err := defaultActorHarness(LiveActor{Harness: "stranger"}, nil, nil); err == nil {
		t.Error("an unlisted harness has an actor adapter")
	}
}
