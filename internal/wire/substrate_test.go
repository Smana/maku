// SPDX-License-Identifier: Apache-2.0

package wire

import (
	"encoding/json"
	"testing"
)

func TestSubstrateWireRoundTrip(t *testing.T) {
	stall := int32(80)
	cont := int32(2)
	req := BootstrapRequest{
		RunID:            "abcdefgh",
		Role:             "implementer",
		Repository:       "owner/repo",
		Branch:           "agent/abcdefgh",
		DataClass:        "public",
		RoomID:           "3buqdlot",
		Task:             "Fix bug",
		Rules:            "Follow rules",
		GatewayURL:       "https://maku-gateway.agent-system.svc:8080/v1",
		RoomToolsURL:     "https://maku-broker.agent-system.svc:8090/mcp",
		Services:         []string{"postgres", "redis"},
		Loop:             BootstrapLoop{Checks: true, StallSteps: &stall, Continuations: &cont},
		SafeOutputs:      []string{"pr", "push"},
		WaitInstallClose: true,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal BootstrapRequest: %v", err)
	}
	var got BootstrapRequest
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal BootstrapRequest: %v", err)
	}
	if got.RunID != req.RunID || !got.WaitInstallClose || got.Loop.StallSteps == nil || *got.Loop.StallSteps != 80 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	st := HarnessStatus{
		RunID:             "abcdefgh",
		Phase:             HarnessPhaseRunning,
		OpenCodeSessionID: "ses_123",
		OpenCodePassword:  "ephemeral",
		OpenCodeTerminal:  false,
	}
	rawSt, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("marshal HarnessStatus: %v", err)
	}
	var gotSt HarnessStatus
	if err := json.Unmarshal(rawSt, &gotSt); err != nil {
		t.Fatalf("unmarshal HarnessStatus: %v", err)
	}
	if gotSt != st {
		t.Fatalf("status round-trip = %+v, want %+v", gotSt, st)
	}
}
