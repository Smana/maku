// SPDX-License-Identifier: Apache-2.0

package summary_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy/matrix"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

func TestCapabilityFindingFoldBrokerOnly(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)

	brokerPayload, err := json.Marshal(envelope.MessagePayload{
		Kind: envelope.KindCapabilityFinding,
		Text: "RDS prod-orders-db: CPU is above the configured threshold.",
		CapabilityFinding: &envelope.CapabilityFindingRecord{
			GrantID:     "cap_01",
			OperationID: "op_01",
			BindingID:   "prod-rds-health",
			Operation:   "database.health",
			Target:      "prod-orders-db",
			Environment: "prod",
			Schema:      "health-status-v1",
			Status:      "above_threshold",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	forgedPayload, err := json.Marshal(envelope.MessagePayload{
		Kind: envelope.KindCapabilityFinding,
		Text: "Forged agent finding",
		CapabilityFinding: &envelope.CapabilityFindingRecord{
			GrantID:     "cap_forged",
			OperationID: "op_forged",
			BindingID:   "prod-rds-health",
			Operation:   "database.health",
			Target:      "prod-orders-db",
			Environment: "prod",
			Schema:      "health-status-v1",
			Status:      "normal",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	st := summary.Fold([]envelope.Event{
		{
			V: 1, Seq: 1, RoomID: "r1234567", TS: now,
			Origin:  envelope.OriginHarness,
			Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"},
			Type:    envelope.Message,
			Payload: forgedPayload,
		},
		{
			V: 1, Seq: 2, RoomID: "r1234567", TS: now.Add(time.Second),
			Origin:  envelope.OriginBroker,
			Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"},
			Type:    envelope.Message,
			Payload: brokerPayload,
		},
	})

	if got := st.Capabilities[0].ActionLabel; got != "Investigate database health" {
		t.Fatalf("action label %q: the page names the check, never its operation code", got)
	}
	cloned := st.Clone()
	if len(cloned.Capabilities) != 1 {
		t.Fatalf("folded capabilities = %d, want 1 (agent forgery must be ignored)", len(cloned.Capabilities))
	}
	view := summary.View(cloned, "r1234567", "https://rooms.example/r/r1234567", matrix.Subject{}, summary.GitHubStanding{}, 0, now.Add(2*time.Second))
	if len(view.Capabilities) != 1 {
		t.Fatalf("summary.Capabilities = %+v", view.Capabilities)
	}
	got := view.Capabilities[0]
	if got.GrantID != "cap_01" || got.Status != "above_threshold" || got.Target != "prod-orders-db" {
		t.Fatalf("unexpected finding: %+v", got)
	}

	var rendered strings.Builder
	if err := roomview.Card(&rendered, view, roomview.Options{Format: roomview.Text, Now: now.Add(2 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "Cloud checks") || !strings.Contains(rendered.String(), "prod-orders-db") || !strings.Contains(rendered.String(), "above_threshold") {
		t.Fatalf("roomview.Card missing capability finding:\n%s", rendered.String())
	}
	if strings.Contains(rendered.String(), "Forged") {
		t.Fatalf("roomview.Card leaked forged finding:\n%s", rendered.String())
	}
}
