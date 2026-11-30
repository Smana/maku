// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"testing"
)

// Socket Mode's events_api payload is the Events API callback, unsigned: the socket itself is Slack's
// proof. It runs the HTTP path's event_id dedupe, so Slack's redelivery of one event is handled once,
// and drops an event from another workspace or one with no id.
func TestSocketEventDedupesLikeTheHTTPPath(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	mention := `{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1729.0001","text":"<@U0BOT> fix the docs links"}`
	ctx := context.Background()
	rig.app.SocketEvent(ctx, []byte(rig.eventBody("Ev1", mention)))
	rig.app.SocketEvent(ctx, []byte(rig.eventBody("Ev1", mention)))
	if n := len(rig.broker.handoffs); n != 1 {
		t.Fatalf("a redelivered event was planned %d times, want 1", n)
	}
	if n := rig.metrics.count("events", "duplicate"); n != 1 {
		t.Fatalf("events/duplicate = %d, want 1", n)
	}
	rig.app.SocketEvent(ctx, []byte(rig.eventBodyTeam("T09OTHER", "Ev2", mention)))
	rig.app.SocketEvent(ctx, []byte(rig.eventBody("", mention)))
	rig.app.SocketEvent(ctx, []byte(`not json`))
	if n := len(rig.broker.handoffs); n != 1 {
		t.Fatalf("another workspace, a missing id or a bad body was planned: %d handoffs", n)
	}
}

// Socket Mode's interactive payload is the interaction JSON, not the form the HTTP door reads: it is
// accepted with the same checks and handled in the worker that took it, with no second queue slot, so
// a click the runner ACKed is never refused afterwards for a full queue.
func TestSocketInteractiveRunsInTheWorkerThatTookIt(t *testing.T) {
	rig := approvalsRig(t)
	seedCard(t, rig, cardTS, cardApprovalID)
	rig.app.Async = func(func()) { t.Fatal("a socket click took a second queue slot") }
	ctx := context.Background()
	rig.app.SocketInteractive(ctx, []byte(pressPayload(t, nil)))
	if n := len(rig.broker.decisions); n != 1 {
		t.Fatalf("decisions %d, want 1", n)
	}
	if d := rig.broker.decisions[0]; d.Transport != "socket" || d.Proof != nil || d.User != "U02DEF" || d.Room == "" {
		t.Fatalf("%+v", d)
	}
	rig.app.SocketInteractive(ctx, []byte(pressPayload(t, nil)))
	if n := len(rig.broker.decisions); n != 1 {
		t.Fatalf("a redelivered click decided again: %d", n)
	}
	rig.app.SocketInteractive(ctx, []byte(pressPayload(t, func(m map[string]any) { m["team"] = map[string]any{"id": "T09OTHER"} })))
	rig.app.SocketInteractive(ctx, []byte(`{"type":"view_submission"}`))
	if n := len(rig.broker.decisions); n != 1 {
		t.Fatalf("another workspace or another payload type decided: %d", n)
	}
	if n := rig.metrics.count("interactions", "ignored"); n != 2 {
		t.Fatalf("interactions/ignored = %d, want 2", n)
	}
}
