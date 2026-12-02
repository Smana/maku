// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/Smana/maku/internal/chat"
)

type slackEnvelope struct {
	Type      string          `json:"type"`
	Challenge string          `json:"challenge"`
	TeamID    string          `json:"team_id"`
	EventID   string          `json:"event_id"`
	Event     json.RawMessage `json:"event"`
}

type slackEvent struct {
	Type     string `json:"type"`
	Subtype  string `json:"subtype"`
	Channel  string `json:"channel"`
	User     string `json:"user"`
	BotID    string `json:"bot_id"`
	Text     string `json:"text"`
	TS       string `json:"ts"`
	ThreadTS string `json:"thread_ts"`
	Reaction string `json:"reaction"`
	// Tab is app_home_opened's: "home" or "messages".
	Tab  string `json:"tab"`
	Item struct {
		Type    string `json:"type"`
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	} `json:"item"`
}

// maxSlackBody is Slack's own cap on one request, and the broker's (chatRawBodyMax).
const maxSlackBody = 1 << 20

// proofHeaders are the request headers forwarded with its raw body as chat.RawProof: the two the
// broker's Slack verifier reads, and the content type that tells a click from an event. Nothing else
// of the request leaves the App.
var proofHeaders = []string{"X-Slack-Signature", "X-Slack-Request-Timestamp", "Content-Type"}

// proofOf is the request's raw bytes and its proof headers, verbatim.
func proofOf(h http.Header, body []byte) *chat.RawProof {
	p := &chat.RawProof{Headers: map[string]string{}, Body: body}
	for _, k := range proofHeaders {
		if v := h.Get(k); v != "" {
			p.Headers[k] = v
		}
	}
	return p
}

// Events is the Events API door (v5 §3.2): the App holds no signing secret, so nothing is acted on
// before the broker has verified it. Two body shapes arrive here (D11, §6): Slack's JSON events,
// which are verified through POST /api/chat/verify before they are read further, and its
// form-encoded button presses, told apart by content type. A press in the write grammar is not
// verified here: its raw request rides to the broker's action route as chat.RawProof, which verifies
// and fences it there; every other press is verified first (R-B3).
//
// Outside the Events API it answers 404 itself (I1): an unsigned door must never be reachable,
// whatever mounts it. Socket Mode's payloads enter through acceptedPress and dispatch instead.
func (a *App) Events() http.Handler {
	door := a.door()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.transport() != chat.TransportEvents {
			http.NotFound(w, r)
			return
		}
		door.ServeHTTP(w, r)
	})
}

// brokerEdgeEvents are the event types the broker's /api/chat/verify answers (its slackEdgeEvents):
// any other one would come back refused and be retried by Slack, so it is answered 200 unread.
var brokerEdgeEvents = map[string]bool{"app_mention": true, "message": true, "app_home_opened": true}

// door is the one door's handling, the events transport's checks included when the App is on it.
// Unsigned (a test rig on the default transport) it verifies nothing: only Events serves it.
func (a *App) door() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		// The header alone names the route, so a refusal before the body is read is counted where
		// the request was going.
		press := isForm(r.Header.Get("Content-Type"))
		route := "events"
		if press {
			route = "interactions"
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSlackBody))
		if err != nil {
			a.count(ctx, route, "too_large")
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		proof := proofOf(r.Header, body)
		if press {
			a.handleInteraction(w, r, body, proof) // §6: the second body shape, one door
			return
		}
		var env slackEnvelope
		if json.Unmarshal(body, &env) != nil {
			a.count(ctx, "events", "bad_request")
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		// Under the Events API every edge event is verified by the broker. Unsigned, the door is
		// reached only by a test rig (Events answers 404 off the Events API).
		signed := a.transport() == chat.TransportEvents
		switch env.Type {
		case "url_verification":
			if signed {
				if _, ok := a.verified(ctx, w, "events", proof); !ok {
					return
				}
			}
			a.count(ctx, "events", "ok")
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, env.Challenge)
		case "event_callback":
			var head struct {
				Type string `json:"type"`
			}
			if signed && (json.Unmarshal(env.Event, &head) != nil || !brokerEdgeEvents[head.Type]) {
				// An event the broker does not verify (reaction_added, R-B3b): nothing is done with it,
				// so it is answered before any broker call and Slack does not retry it.
				a.count(ctx, "events", "ignored")
				w.WriteHeader(http.StatusOK)
				return
			}
			if signed {
				ws, ok := a.verified(ctx, w, "events", proof)
				if !ok {
					return
				}
				if ws != env.TeamID {
					// The broker verified another workspace than the envelope names: nothing to act on.
					a.count(ctx, "events", "ignored")
					w.WriteHeader(http.StatusOK)
					return
				}
			}
			// Deduplicated only once verified, so a forged request cannot burn a real event's id.
			if env.EventID == "" || !a.events.add(env.EventID) {
				a.count(ctx, "events", "duplicate")
				w.WriteHeader(http.StatusOK)
				return
			}
			if !a.enqueue(func() {
				hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
				defer cancel()
				a.count(hctx, "events", a.handle(hctx, env))
			}) {
				// Full or draining: Slack retries a non-2xx, so the event is not lost, and its id
				// is forgotten so that retry is handled rather than read as a duplicate.
				a.events.forget(env.EventID)
				a.count(ctx, "events", "busy")
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			a.count(ctx, "events", "ignored")
			w.WriteHeader(http.StatusOK)
		}
	})
}

// verifyTimeout caps edge /api/chat/verify calls so a slow broker or token fetch never pushes the
// Events/Interactions ACK past Slack's three-second window.
const verifyTimeout = 2500 * time.Millisecond

// verified asks the broker whether Slack signed proof and answers the verified workspace. On a
// refusal it has already answered: 401 for the broker's refusal (a bad or stale signature, another
// workspace), 503 when the broker could not be asked, which Slack retries.
func (a *App) verified(ctx context.Context, w http.ResponseWriter, route string, proof *chat.RawProof) (string, bool) {
	if proof.Headers["X-Slack-Signature"] == "" || proof.Headers["X-Slack-Request-Timestamp"] == "" {
		// Nothing for the broker to verify: refused here, at no broker call.
		a.count(ctx, route, "bad_signature")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	vctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	ws, err := a.Broker.Verify(vctx, *proof)
	switch {
	case errors.Is(err, chat.ErrUnverified):
		a.count(ctx, route, "bad_signature")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	case err != nil:
		a.log().Warn("slack verify failed", "route", route, "err", err)
		a.count(ctx, route, "unavailable")
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return "", false
	}
	return ws, true
}

// isForm reports whether the request carries Slack's interactivity body shape (§6 step 2): the one
// content type its button presses come in. Anything else is the JSON events path, byte-for-byte.
func isForm(contentType string) bool {
	ct, _, err := mime.ParseMediaType(contentType)
	return err == nil && ct == "application/x-www-form-urlencoded"
}

// handle runs one event and names its outcome for the counter.
func (a *App) handle(ctx context.Context, env slackEnvelope) string {
	var ev slackEvent
	// One workspace: a Slack Connect peer's events carry its own team_id. A bot's event (bot_id)
	// is never a person's mention, reply or DM.
	if json.Unmarshal(env.Event, &ev) != nil || !teamRE.MatchString(env.TeamID) || env.TeamID != a.TeamID || ev.BotID != "" {
		return "ignored"
	}
	switch {
	case ev.Type == "app_mention":
		return a.mention(ctx, ev)
	case ev.Type == "message" && isDM(ev.Channel):
		return a.dm(ctx, ev)
	case ev.Type == "app_home_opened":
		return a.homeOpened(ctx, env.TeamID, ev)
	case ev.Type == "message":
		return a.reply(ctx, ev)
	}
	return "ignored"
}

// homeOpened publishes the viewer's App Home (v5 §5.3): read-only, so a failure costs a reload.
func (a *App) homeOpened(ctx context.Context, team string, ev slackEvent) string {
	if a.Home == nil || !userRE.MatchString(ev.User) {
		return "ignored"
	}
	if err := a.Home.HandleOpened(ctx, team, ev.User, ev.Tab); err != nil {
		a.log().Warn("app home not published", "err", err)
		return "error"
	}
	return "published"
}
