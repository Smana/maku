// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intent"
)

type fakeIntentModel struct {
	mu    sync.Mutex
	calls int
}

func (m *fakeIntentModel) Classify(context.Context, string, string) ([]byte, intent.Usage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return []byte(`{"intent":"stop","text":"","confidence":0.95}`), intent.Usage{}, nil
}

func (m *fakeIntentModel) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func toolErrText(out map[string]any) string {
	b, _ := json.Marshal(out)
	return string(b)
}

// D7: Tier-1 intent_classify is retired and never listed or executed on /mcp, even if Server.Intents
// is populated — zero model gateway calls are ever made.
func TestIntentClassifyRetired_NeverListedOrCalled(t *testing.T) {
	model := &fakeIntentModel{}
	e := setup(t, mcpOn, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Intents = &IntentClassifier{
			Principal: "system:slack-app",
			TeamID:    "T01ABC",
			Model:     model,
			Alias:     "tier-light",
		}
	})

	for name, h := range map[string]map[string][]string{
		"slack-app": bearer("slack-app"),
		"human":     viaRoomctl("dev"),
	} {
		t.Run("not listed for "+name, func(t *testing.T) {
			if got := toolNames(t, e, h); strings.Contains(got, "intent_classify") {
				t.Fatalf("retired intent_classify still listed for %s: %s", name, got)
			}
		})
	}

	args := map[string]any{
		"team": "T01ABC", "user": "U02DEF", "channel": "C01ABC",
		"reply": "please stop the task", "phase": "running", "room": roomID,
	}
	_, out := rpc(t, e, bearer("slack-app"), "tools/call", map[string]any{"name": "intent_classify", "arguments": args})
	if rpcCode(out) != -32602 || !strings.Contains(toolErrText(out), "unknown tool: intent_classify") {
		t.Fatalf("calling retired intent_classify = %v, want -32602 unknown tool", out)
	}
	if model.count() != 0 {
		t.Fatalf("retired intent_classify invoked model %d times, want 0", model.count())
	}
}
