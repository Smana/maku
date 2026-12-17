// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"
)

// Rate-limiting a tools/call returns a BlockResult tool error (Speak human D6), not a JSON-RPC error.
func TestMCPRateLimitOnToolsCallReturnsBlockResult(t *testing.T) {
	e := setup(t, mcpOn)
	var limited map[string]any
	for range 30 {
		_, out := rpc(t, e, viaRoomctl("dev"), "tools/call", map[string]any{"name": "inbox", "arguments": map[string]any{}})
		if res, ok := out["result"].(map[string]any); ok && res["isError"] == true {
			if sc, _ := res["structuredContent"].(map[string]any); sc["code"] == "rate_limited" {
				limited = res
				break
			}
		}
	}
	if limited == nil {
		t.Fatal("expected a rate_limited BlockResult after exceeding burst")
	}
	b, _ := json.Marshal(limited)
	if !strings.Contains(string(b), "Maku is busy.") || !strings.Contains(string(b), `"audience":["user"]`) {
		t.Fatalf("unexpected rate_limited result: %s", b)
	}
}
