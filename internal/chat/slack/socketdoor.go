// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"net/url"
)

// Socket Mode's door (v5 §3.2, the default transport): SocketRunner hands each envelope's payload to
// SocketEvent or SocketInteractive through SocketDispatch, the App's own pool, and ACKs it once the pool
// took it. The payloads are unsigned: the WebSocket, opened with the app-level token, is what proves
// they are Slack's, so nothing here asks the broker to verify them; a write click carries the identity
// envelope to the broker's action route, as every socket click does.
//
// The handlers run in the worker that took the envelope: the event_id dedupe happens there, so an
// envelope the pool refused was never marked seen and Slack's redelivery is handled, and a click's
// family runs its work in place rather than asking the queue for a second slot an ACKed click could
// no longer be refused for.

// SocketDispatch is SocketRunner.Dispatch: the App's bounded pool, false when it is full or draining.
func (a *App) SocketDispatch(f func()) bool { return a.enqueue(f) }

// SocketDropped is SocketRunner.OnDrop: an envelope the pool refused, counted as the HTTP path counts
// its 503, under its route's busy.
func (a *App) SocketDropped(typ string) {
	route := "events"
	if typ == "interactive" {
		route = "interactions"
	}
	a.count(context.Background(), route, "busy")
}

// SocketEvent is SocketRunner.OnEvent: an events_api payload, the Events API callback body.
func (a *App) SocketEvent(ctx context.Context, payload []byte) {
	var env slackEnvelope
	if json.Unmarshal(payload, &env) != nil || env.Type != "event_callback" {
		a.count(ctx, "events", "ignored")
		return
	}
	if env.EventID == "" || !a.events.add(env.EventID) {
		a.count(ctx, "events", "duplicate")
		return
	}
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
	defer cancel()
	a.count(hctx, "events", a.handle(hctx, env))
}

// SocketInteractive is SocketRunner.OnInteractive: an interactive payload, the interaction JSON the
// HTTP door receives form-encoded. It handles native modal view_submissions and block_actions clicks
// through the same checks and dispatch.
func (a *App) SocketInteractive(ctx context.Context, payload []byte) {
	if a.handleViewSubmissionSocket(ctx, payload) {
		return
	}
	in, ok := a.acceptedPress([]byte(url.Values{"payload": {string(payload)}}.Encode()))
	if !ok {
		a.count(ctx, "interactions", "ignored")
		return
	}
	in.inline = true
	if outcome := a.dispatch(ctx, in); outcome != "queued" {
		a.count(ctx, "interactions", outcome)
	}
}

// enqueueFor runs a click family's work: in the worker already running it for a socket click, else on
// the pool, false when that is full.
func (a *App) enqueueFor(in interaction, f func()) bool {
	if in.inline {
		f()
		return true
	}
	return a.enqueue(f)
}
