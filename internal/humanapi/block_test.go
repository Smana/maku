// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/fanout"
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

func TestEverydayToolsReturnUserAudienceBlocks(t *testing.T) {
	clock := &stepClock{now: time.Date(2026, 6, 15, 11, 12, 0, 0, time.UTC)}
	e := setup(t, mcpDirectOn, clock.on)

	for _, tc := range []struct {
		name      string
		args      map[string]any
		wantBlock string
		wantAgent string
	}{
		{name: "inbox", args: map[string]any{}, wantBlock: "**Nothing is waiting on you.**"},
		{name: "task", args: map[string]any{"task": roomID}, wantBlock: "**Running:"},
		{name: "wait", args: map[string]any{"task": roomID}, wantBlock: "Nothing new yet.", wantAgent: "Call wait again."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, out := rpc(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": tc.name, "arguments": tc.args})
			b, _ := json.Marshal(out["result"])
			s := string(b)
			if !strings.Contains(s, `"audience":["user"]`) || !strings.Contains(s, tc.wantBlock) {
				t.Fatalf("%s missing user block %q: %s", tc.name, tc.wantBlock, s)
			}
			if tc.wantAgent != "" && (!strings.Contains(s, `"audience":["assistant"]`) || !strings.Contains(s, tc.wantAgent)) {
				t.Fatalf("%s missing assistant hint %q: %s", tc.name, tc.wantAgent, s)
			}
		})
	}
}

// Nobody works on a task that waits for another issue, or for its paused project: its block says what comes first.
func TestTheTaskBlockSaysWhatATaskWaitsFor(t *testing.T) {
	for _, tc := range []struct {
		room        func(v *hubView, id, repo string) *v1alpha1.Room
		waits, next string
	}{
		{waitingRoom, "Waits for #12", "it starts once #12 is merged"},
		{pausedRoom, "Waiting — its project is paused", "it starts once someone resumes the project"},
	} {
		e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, tc.room(v, roomID, "Smana/a")) })
		_, out := rpc(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "task", "arguments": map[string]any{"task": roomID}})
		b, _ := json.Marshal(out["result"])
		if got := string(b); !strings.Contains(got, tc.waits) || !strings.Contains(got, tc.next) || strings.Contains(got, "is working on it") {
			t.Fatalf("%s: %s", tc.waits, got)
		}
	}
}
