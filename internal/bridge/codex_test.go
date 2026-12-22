// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/envelope"
)

// testdata/codex-session.json is one session of the pinned Codex binary behind codex_driver.py
// (images/maku-codex/tests/record.py writes it): an accepted command, a rejected one, a patch and an
// MCP call. The OpenHands adapter reads it, and the room sees every call with its class and its end.
func TestTheRoomReadsACodexSession(t *testing.T) {
	page, err := os.ReadFile("testdata/codex-session.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/conversations/c/events/search" {
			t.Errorf("the adapter asked for %s", r.URL.Path)
		}
		_, _ = w.Write(page)
	}))
	defer srv.Close()
	api, err := NewHarnessForKind(HarnessCodex, srv.URL, "c")
	if err != nil {
		t.Fatal(err)
	}
	h, ok := api.(*Harness)
	if !ok {
		t.Fatalf("codex is read by %T", api)
	}
	h.hc = srv.Client()
	events, _, err := h.Next(t.Context(), Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events {
		for _, m := range Map(e, runID) {
			switch m.Type {
			case envelope.ToolCall:
				var p envelope.ToolCallPayload
				if err := json.Unmarshal(m.Payload, &p); err != nil {
					t.Fatal(err)
				}
				got = append(got, p.CallID+" "+p.Tool+" "+string(Classifier{}.Classify(p.Tool, p.Args, p.Risk)))
			case envelope.ToolResult:
				var p envelope.ToolResultPayload
				if err := json.Unmarshal(m.Payload, &p); err != nil {
					t.Fatal(err)
				}
				got = append(got, p.CallID+" "+p.Status)
			default:
				got = append(got, string(m.Type))
			}
		}
	}
	want := []string{
		"message",
		"c1 shell " + string(Plain), "c1 ok",
		"c2 shell " + string(ForgeOther), "c2 rejected", // a force push
		"c3 patch " + string(Plain), "c3 ok",
		"c4 platform_echo " + string(MCPWrite), "c4 ok",
		"message",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the room reads\n%q, want\n%q", got, want)
	}
}
