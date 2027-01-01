// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

func cancelRig(fc *fakeCancels) option {
	return func(s *Server, h *fanout.Hub, v *hubView) {
		actorOn(&actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}})(s, h, v)
		s.Actor.Cancels = fc
	}
}

func TestMCPCancel(t *testing.T) {
	own := viaMCP("own", "X-Test-Token", "tok-own")
	args := map[string]any{"task": roomID, "discard": true}
	fc := &fakeCancels{result: "cancelled"}
	e := setup(t, mcpDirectOn, cancelRig(fc))
	_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": args}, formCaps)
	res, _, _ := result28(out)
	if res["resultType"] != "input_required" || len(fc.calls) != 0 {
		t.Fatalf("%v", out)
	}
	_, out = rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": args, "inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true, "discard": false}}}}, formCaps)
	_, sc, _ := result28(out)
	if sc["result"] != "cancelled" || len(fc.calls) != 1 || fc.calls[0] != (cancelCall{roomID, "tok-own", false}) {
		t.Fatalf("%v %+v", out, fc.calls)
	}
	// A discard of a task that asks about a dropped issue takes what waits behind it along: the form says so.
	asks := setup(t, mcpDirectOn, cancelRig(&fakeCancels{}), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, askingRoom(v, roomID, "Smana/a", envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped, Behind: 2}))
	})
	_, out = rpc28(t, asks, own, "tools/call", map[string]any{"name": "cancel", "arguments": args}, formCaps)
	if raw, _ := json.Marshal(out); strings.Count(string(raw), ", and the tasks that wait behind it (2)") != 2 {
		t.Fatalf("%s", raw)
	}
	noForms := setup(t, mcpDirectOn, cancelRig(&fakeCancels{}))
	got := call(t, noForms, own, "cancel", args)
	if got.isError || !strings.Contains(got.text, "**Not cancelled**") || !strings.Contains(got.text, "`maku cancel "+roomID+" --discard`") {
		t.Fatalf("%+v", got)
	}
}
