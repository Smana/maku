// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/chat"
)

// slackSign is Slack's v0 signature, as Slack (and only the broker, in production) computes it.
func slackSign(secret, ts, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("v0:" + ts + ":" + body))
	return "v0=" + hex.EncodeToString(m.Sum(nil))
}

// fakeVerify is the broker's POST /api/chat/verify: it holds the signing secret the App does not,
// answers {"ok":true} for a signed request (a url_verification carries no team, so no workspace) and
// 401 {"ok":false} otherwise, and records every request it was sent.
type fakeVerify struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []chat.RawProof
}

func newFakeVerify(t *testing.T) *fakeVerify {
	t.Helper()
	f := &fakeVerify{}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/chat/verify" || r.Header.Get("Authorization") != "Bearer slack" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		f.mu.Lock()
		f.seen = append(f.seen, chat.RawProof{Headers: map[string]string{
			"X-Slack-Signature":         r.Header.Get("X-Slack-Signature"),
			"X-Slack-Request-Timestamp": r.Header.Get("X-Slack-Request-Timestamp"),
		}, Body: body})
		f.mu.Unlock()
		ts := r.Header.Get("X-Slack-Request-Timestamp")
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Slack-Signature") != slackSign(rigSecret, ts, string(body)) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"ok":false}`)
			return
		}
		if bytes.Contains(body, []byte(`"url_verification"`)) {
			_, _ = io.WriteString(w, `{"ok":true}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"workspace":"T01ABC"}`)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeVerify) calls() []chat.RawProof {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]chat.RawProof(nil), f.seen...)
}

// verifyingBroker is the rig's broker with Verify answered by the real client against fakeVerify.
type verifyingBroker struct {
	BrokerAPI
	real chat.Broker
}

func (b verifyingBroker) Verify(ctx context.Context, p chat.RawProof) (string, error) {
	return b.real.Verify(ctx, p)
}

// eventsTransport puts rig's App on the Events API, its Verify served by f through the real client.
func eventsTransport(rig *appRig, f *fakeVerify) {
	rig.app.Transport = chat.TransportEvents
	rig.app.Broker = verifyingBroker{BrokerAPI: rig.app.Broker, real: chat.Broker{URL: f.srv.URL, HC: f.srv.Client(),
		Tokens: &chat.Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
			return &oauth2.Token{AccessToken: "slack", Expiry: time.Now().Add(time.Hour)}, nil
		}}}}
}

// v5 §3.2: the App holds no signing secret. An edge event is acted on only once the broker's
// /api/chat/verify said Slack signed it; a refusal is 401 with nothing acted on. A write click is not
// verified at the edge: its raw form body and Slack's two signature headers ride, unchanged, into the
// write's chat.RawProof, where the broker verifies and fences them.
func TestSlackEvents_CallsBrokerVerifyAndNeverHoldsSecret(t *testing.T) {
	rig, _ := actsRig(t, "stop")
	asRequested(rig)
	f := newFakeVerify(t)
	eventsTransport(rig, f)

	challenge := `{"type":"url_verification","challenge":"abc123","token":"x"}`
	w := rig.postEvents(challenge, true)
	if w.Code != http.StatusOK || w.Body.String() != "abc123" {
		t.Fatalf("a signed challenge: %d %q", w.Code, w.Body.String())
	}
	if got := f.calls(); len(got) != 1 || string(got[0].Body) != challenge ||
		got[0].Headers["X-Slack-Signature"] != slackSign(rigSecret, strconv.FormatInt(rig.now.Unix(), 10), challenge) {
		t.Fatalf("the broker was sent %+v, want the challenge verbatim with its signature", got)
	}
	w = rig.postEvents(challenge, false)
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "abc123") {
		t.Fatalf("an unsigned challenge: %d %q, want 401 and no challenge", w.Code, w.Body.String())
	}
	if n := rig.metrics.count("events", "bad_signature"); n != 1 {
		t.Fatalf("events/bad_signature counted %d, want 1", n)
	}

	// An unsigned event_callback is refused before it is deduplicated or handled; its signed
	// delivery is then handled once.
	posts := len(rig.posts())
	stop := rig.eventBody("EvStop", `{"type":"app_mention","channel":"C03","user":"U02DEF","thread_ts":"`+proposalThreadTS+
		`","ts":"1729.9001","text":"<@U0BOT> stop"}`)
	rig.slack.seed(Message{TS: "1729.9001", ThreadTS: proposalThreadTS, User: "U02DEF", Text: "<@U0BOT> stop"})
	if st := rig.postEvents(stop, false).Code; st != http.StatusUnauthorized || len(rig.posts()) != posts {
		t.Fatalf("an unsigned event: %d, %d posts", st, len(rig.posts())-posts)
	}
	if st := rig.postEvents(stop, true).Code; st != http.StatusOK || len(rig.posts()) != posts+1 {
		t.Fatalf("the signed event was not handled after the forged one: %d, %d posts", st, len(rig.posts())-posts)
	}
	confirm := rig.lastPost()

	// The Confirm's click: no verify call, and its proof is the request as Slack sent it.
	before := len(f.calls())
	id, value := confirmOf(t, confirm)
	body := formBody(pressPayload(t, func(m map[string]any) {
		m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
		m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
		m["actions"] = action(id, value)
	}))
	if st := rig.postInteraction(body); st != http.StatusOK {
		t.Fatalf("the Confirm: %d", st)
	}
	if n := len(f.calls()) - before; n != 0 {
		t.Fatalf("a write click was sent to /api/chat/verify %d times; the action route verifies it", n)
	}
	calls := rig.broker.stoppedCalls()
	if len(calls) != 1 {
		t.Fatalf("stops = %+v, want one", calls)
	}
	ts := strconv.FormatInt(rig.now.Unix(), 10)
	got := calls[0]
	if got.Transport != chat.TransportEvents || got.Action != chat.ActionConfirmStop || got.Room != answerRoom ||
		got.Workspace != "" || got.User != "" || got.Value != "" || got.Proof == nil ||
		string(got.Proof.Body) != body || got.Proof.Headers["X-Slack-Signature"] != slackSign(rigSecret, ts, body) ||
		got.Proof.Headers["X-Slack-Request-Timestamp"] != ts {
		t.Fatalf("the stop sent %+v, want the events request with the click's raw proof", got)
	}
	// The same proof as the core reads it (IncomingEvent.Proof).
	in, ok := rig.app.acceptedPress([]byte(body))
	in.Proof = got.Proof
	if ev := in.event(); !ok || ev.Proof != got.Proof || ev.Transport != chat.TransportEvents || ev.Action.BoundText != "" {
		t.Fatalf("event = %+v", ev)
	}

	// R-B3: a click outside the grammar (the line's Stop, which opens a Confirm) is verified first,
	// and a forged one does nothing.
	rig.webhook(`{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"review_requested"}`)
	line := rig.lastPost()
	posts = len(rig.posts())
	open := formBody(pressPayload(t, func(m map[string]any) {
		m["container"] = map[string]any{"type": "message", "message_ts": line.ts, "channel_id": "C03"}
		m["message"] = map[string]any{"ts": line.ts}
		m["actions"] = action(actionActStop, actValue(actStop, answerRoom))
	}))
	if st := rig.postInteractionAs(open, formCT, rig.now.Unix(), false); st != http.StatusUnauthorized || len(rig.posts()) != posts {
		t.Fatalf("a forged Stop button: %d, %d posts", st, len(rig.posts())-posts)
	}
	before = len(f.calls())
	if st := rig.postInteraction(open); st != http.StatusOK || len(f.calls()) != before+1 || len(rig.posts()) != posts+1 {
		t.Fatalf("a signed Stop button: %d, %d verify calls, %d posts", st, len(f.calls())-before, len(rig.posts())-posts)
	}
}

// R26 and the 1 MiB cap: an event_id is handled once, an unverified event is 401 and counted, a broker
// that cannot be asked is 503 (Slack retries), a body over 1 MiB is 413, and url_verification echoes
// the challenge once verified.
func TestEventsEnvelope(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.app.Transport = chat.TransportEvents
	body := rig.eventBody("Ev-fixed", `{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1729.0001","text":"<@U0BOT> Smana/ai-native-ref t\nb"}`)
	for range 2 {
		if st := rig.postEvents(body, true).Code; st != 200 {
			t.Fatal(st)
		}
	}
	if len(rig.posts()) != 1 {
		t.Fatalf("a retried event_id drafted twice: %d posts", len(rig.posts()))
	}
	rig.broker.verifyErr = chat.ErrUnverified
	if st := rig.postEvents(rig.eventBody("Ev-other", `{"type":"app_mention"}`), false).Code; st != 401 {
		t.Fatalf("unverified: %d", st)
	}
	if rig.metrics.count("events", "bad_signature") != 1 {
		t.Fatal("a bad signature went uncounted")
	}
	rig.broker.verifyErr = errors.New("broker down")
	if st := rig.postEvents(rig.eventBody("Ev-down", `{"type":"app_mention"}`), true).Code; st != http.StatusServiceUnavailable {
		t.Fatalf("broker down: %d, want 503", st)
	}
	rig.broker.verifyErr = nil
	if st := rig.postEvents(`{"type":"event_callback","pad":"`+strings.Repeat("a", maxSlackBody)+`"}`, true).Code; st != http.StatusRequestEntityTooLarge {
		t.Fatalf("over 1 MiB: %d, want 413", st)
	}
	w := rig.postEvents(`{"type":"url_verification","challenge":"abc123"}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "abc123") {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}

// M4: one workspace. An event from another team (a Slack Connect peer) does nothing.
func TestOtherWorkspaceIsDropped(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.mention("C03", "1729.0001", draftText)
	draft := rig.lastPost()
	n := len(rig.posts())
	rig.eventTeam("T09OTHER", `{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1729.0002","text":`+jsonString(draftText)+`}`)
	rig.eventTeam("T09OTHER", `{"type":"reaction_added","user":"U02DEF","reaction":"white_check_mark","item":{"type":"message","channel":"C03","ts":"`+draft.ts+`"}}`)
	if len(rig.posts()) != n || len(rig.broker.all()) != 1 { // the one IssueDraft of the first mention
		t.Fatalf("a foreign workspace's event was handled: %d posts, %d calls", len(rig.posts()), len(rig.broker.all()))
	}
}

// slackActivity is every Slack call the fake has seen: posts, updates, edits, ephemerals and reads.
func slackActivity(rig *appRig) int {
	f := rig.slack
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.posts) + len(f.updates) + len(f.proposalUpdates) + len(f.ephemerals) + len(f.reads)
}

// C1: under the Events API a write click is verified by the broker alone, so the adapter calls the
// broker first and does nothing visible until it answers a verified outcome. A forged Confirm (a proof
// the broker refuses), even one for a card past its age, makes no Slack call and leaves the card live;
// a broker that cannot be asked is silent too.
func TestSlackEvents_UnsignedWriteClickTouchesNothing(t *testing.T) {
	rig, _ := actsRig(t, "stop")
	eventsTransport(rig, newFakeVerify(t))
	rig.threadMention("U02DEF", "1729.9001", "stop")
	confirm := rig.lastPost()
	id, value := confirmOf(t, confirm)
	forged := func(user string) string {
		return formBody(pressPayload(t, func(m map[string]any) {
			m["user"] = map[string]any{"id": user}
			m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
			m["actions"] = []any{map[string]any{"action_id": id, "value": value, "action_ts": "1729.07" + user[len(user)-2:]}}
		}))
	}
	before := slackActivity(rig)
	for i, code := range []string{"invalid_signature", "stale_timestamp", "replay_detected", "workspace_mismatch", "action_mismatch"} {
		rig.broker.actAnswer = code
		if i == 1 {
			rig.now = rig.now.Add(11 * time.Minute) // a forged click on a card past its age
		}
		if st := rig.postInteractionAs(forged("U09X"+strconv.Itoa(10+i)), formCT, rig.now.Unix(), true); st != http.StatusOK {
			t.Fatalf("%s: %d", code, st)
		}
	}
	rig.broker.actErr = errors.New("broker down")
	if st := rig.postInteractionAs(forged("U09X20"), formCT, rig.now.Unix(), true); st != http.StatusOK {
		t.Fatalf("broker down: %d", st)
	}
	if after := slackActivity(rig); after != before {
		t.Fatalf("forged write clicks made %d Slack calls, want none", after-before)
	}
	if n := len(rig.broker.stoppedCalls()); n != 6 {
		t.Fatalf("the broker was asked %d times, want 6 (it alone verifies)", n)
	}
	if n := rig.metrics.count("interactions", "unverified"); n != 5 {
		t.Fatalf("interactions/unverified counted %d, want 5", n)
	}
}

// I2: the broker's verified refusals are answered precisely. An expired or changed Confirm is closed
// with its own line; another member's click and an unavailable broker leave the card live.
func TestSlackEvents_VerifiedRefusalLines(t *testing.T) {
	for _, tc := range []struct {
		code, line string
		closed     bool
	}{
		{"confirm_expired", actExpiredLine, true},
		{"text_hash_mismatch", actTextChangedLine, true},
		{"target_mismatch", actTargetChangedLine, true},
		{"not_requester", "Only <@U02DEF> confirms this.", false},
		// unavailable is no verified answer: the broker could not check the proof, so it is silent
		// (TestEventsDecideAndActAreSilentWhenTheBrokerCannotVerify).
	} {
		t.Run(tc.code, func(t *testing.T) {
			rig, _ := actsRig(t, "stop")
			eventsTransport(rig, newFakeVerify(t))
			rig.threadMention("U02DEF", "1729.9001", "stop")
			confirm := rig.lastPost()
			rig.broker.actAnswer = tc.code
			pressConfirm(t, rig, "U02DEF", confirm, "1729.0601")
			edits := rig.slack.proposalEdits()
			if tc.closed {
				if len(edits) != 1 || edits[0].text != tc.line || string(edits[0].blocks) != "[]" {
					t.Fatalf("edits = %+v, want the card closed with %q", edits, tc.line)
				}
				return
			}
			w := rig.slack.whispers()
			if len(edits) != 0 || len(w) != 1 || w[0].text != tc.line {
				t.Fatalf("edits %+v, whispers %+v: want the card kept and %q said", edits, w, tc.line)
			}
		})
	}
}

// I1, I3 and the door's cheap refusals: off the Events API the door answers 404 itself; an event type
// the broker does not verify is answered 200 before any broker call; a request with no signature
// headers is 401 at no broker call.
func TestSlackEvents_DoorRefusals(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/slack/events", strings.NewReader(`{"type":"url_verification","challenge":"c"}`))
	w := httptest.NewRecorder()
	rig.app.Events().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("the door under socket: %d, want 404", w.Code)
	}

	f := newFakeVerify(t)
	eventsTransport(rig, f)
	if st := rig.postEvents(rig.eventBody("EvR", `{"type":"reaction_added","user":"U02DEF","reaction":"white_check_mark","item":{"type":"message","channel":"C03","ts":"1729.0001"}}`), false).Code; st != http.StatusOK {
		t.Fatalf("reaction_added: %d, want 200", st)
	}
	if st := rig.postEvents(`{"type":"url_verification","challenge":"c"}`, false).Code; st != http.StatusUnauthorized {
		t.Fatalf("an unsigned challenge: %d, want 401", st)
	}
	if n := len(f.calls()); n != 0 {
		t.Fatalf("the broker was asked %d times, want none", n)
	}
	// Under events the door is Events() itself.
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/slack/events", strings.NewReader(`{"type":"url_verification","challenge":"c"}`))
	w = httptest.NewRecorder()
	rig.app.Events().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("Events() under events, unsigned: %d, want 401", w.Code)
	}
}

// Bug #10: edge Verify calls are bounded by verifyTimeout (2.5 s) so a slow broker or token fetch
// never pushes the Events/Interactions ACK past Slack's 3 s window.
func TestEventsVerifyCapsBrokerTimeout(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.app.Transport = chat.TransportEvents
	var (
		hasDeadline bool
		remaining   time.Duration
	)
	rig.broker.verifyHook = func(ctx context.Context) {
		var dl time.Time
		dl, hasDeadline = ctx.Deadline()
		if hasDeadline {
			remaining = time.Until(dl)
		}
	}
	w := rig.postEvents(`{"type":"url_verification","challenge":"abc123"}`, true)
	if w.Code != http.StatusOK {
		t.Fatalf("verify status = %d", w.Code)
	}
	if !hasDeadline || remaining <= 0 || remaining > verifyTimeout+100*time.Millisecond {
		t.Fatalf("Verify ctx deadline: has=%v remaining=%s, want <= %s", hasDeadline, remaining, verifyTimeout)
	}
}
