// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/metrics"
)

// The chat proof fixtures: the provider's workspace, its sponsored principal and the clock every
// case signs at.
const (
	chatTeam      = "T0123"
	chatPrincipal = "system:slack-app"
	chatSecret    = "8f742231b10e8888abcd99yyyzzz85a5"
)

var chatNow = time.Unix(1_764_420_000, 0)

// memReplay is the fence: what was recorded, keyed by provider/workspace/key, and an error a case
// sets to stand for a database that cannot be reached.
type memReplay struct {
	mu       sync.Mutex
	seen     map[string]bool
	signedAt time.Time // the last recorded key's signed timestamp
	err      error
}

func (m *memReplay) RecordChatReplay(_ context.Context, provider, workspace, key string, signedAt, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return false, m.err
	}
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	m.signedAt = signedAt
	k := provider + "/" + workspace + "/" + key
	if m.seen[k] {
		return false, nil
	}
	m.seen[k] = true
	return true, nil
}

func (m *memReplay) recorded() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.seen)
}

// chatRig is a ChatProof with one Slack provider on transport, its signing secret in a file the
// case may rewrite (rotation), and an in-memory fence.
type chatRig struct {
	proof      *ChatProof
	replay     *memReplay
	secretFile string
}

func newChatRig(t *testing.T, transport string, allowUnsigned bool) *chatRig {
	t.Helper()
	cfg := ProviderConfig{Name: "slack", Principal: chatPrincipal, WorkspaceID: chatTeam, Transport: transport,
		AllowUnsignedDecisions: allowUnsigned}
	r := &chatRig{replay: &memReplay{}}
	if transport == config.ChatTransportEvents {
		r.secretFile = filepath.Join(t.TempDir(), "signing-secret")
		r.rotate(t, chatSecret)
		cfg.SigningSecretFile = r.secretFile
	}
	now := func() time.Time { return chatNow }
	r.proof = &ChatProof{
		Providers: []ProviderConfig{cfg},
		Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{Now: now}},
		Replay:    r.replay,
		Now:       now,
	}
	return r
}

// rotate writes secret where signingSecretFile names it, with the trailing newline a mounted
// Secret often carries.
func (r *chatRig) rotate(t *testing.T, secret string) {
	t.Helper()
	if err := os.WriteFile(r.secretFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// slackSig is Slack's v0 signature of body at ts under secret.
func slackSig(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + ts + ":"))
	mac.Write(body)
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

// signedHeaders is the two headers Slack sends with body, signed at at.
func signedHeaders(secret string, at time.Time, body []byte) map[string]string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return map[string]string{"X-Slack-Signature": slackSig(secret, ts, body), "X-Slack-Request-Timestamp": ts}
}

// blockActions is a Slack block_actions interactive payload, form-encoded as Slack posts it, of a
// card that shows no bound text.
func blockActions(t *testing.T, team, user, actionID, value string) []byte {
	t.Helper()
	return cardActions(t, team, user, actionID, value, nil)
}

// cardActions is blockActions of a card whose maku_text section shows *shown, escaped as Slack
// escapes message text; nil shows no such block.
func cardActions(t *testing.T, team, user, actionID, value string, shown *string) []byte {
	t.Helper()
	message := map[string]any{"ts": "1764419990.000200", "thread_ts": "1764419000.000100"}
	if shown != nil {
		esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(*shown)
		message["blocks"] = []any{
			map[string]any{"type": "context", "block_id": "maku_head", "elements": []any{map[string]string{"type": "mrkdwn", "text": "a card"}}},
			map[string]any{"type": "section", "block_id": "maku_text", "text": map[string]any{"type": "plain_text", "text": esc, "emoji": true}},
		}
	}
	p := map[string]any{
		"type":       "block_actions",
		"team":       map[string]string{"id": team},
		"user":       map[string]string{"id": user, "team_id": team},
		"channel":    map[string]string{"id": "D0CHAT"},
		"container":  map[string]string{"type": "message", "channel_id": "D0CHAT", "message_ts": "1764419990.000200", "thread_ts": "1764419000.000100"},
		"message":    message,
		"trigger_id": "1337.42.abcdef",
		"actions":    []map[string]string{{"action_id": actionID, "value": value, "action_ts": "1764419999.123456"}},
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(url.Values{"payload": {string(b)}}.Encode())
}

// signedAction is the envelope maku-slack sends for an Events API click: the verified bytes in
// proof, and whatever top-level claims a case gives it.
func signedAction(raw []byte, secret string, text string) ChatActionRequest {
	return ChatActionRequest{Provider: "slack", Transport: config.ChatTransportEvents, Room: "r-abc", Text: text,
		Proof: &ChatProofEnvelope{Headers: signedHeaders(secret, chatNow, raw), RawBodyBase64: base64.StdEncoding.EncodeToString(raw)}}
}

// proofCode is err's closed code and status, "" and 0 for no error.
func proofCode(t *testing.T, err error) (string, int) {
	t.Helper()
	if err == nil {
		return "", 0
	}
	var pe *chatProofError
	if !errors.As(err, &pe) {
		t.Fatalf("error %v is not a chat proof refusal", err)
	}
	return pe.Code, pe.Status
}

// verifyServer is a Server with only the chat proof and system:slack-app's bearer: the edge route's
// whole surface.
func verifyServer(r *chatRig) http.Handler {
	s := &Server{Sponsored: sponsoredTokens{"slack-app": sponsoredP, "other-bot": otherBot}, ChatProof: r.proof,
		Now: func() time.Time { return chatNow }}
	return s.Routes()
}

// postVerify posts body to /api/chat/verify as bearer, with Slack's headers h, and returns the
// status and the decoded answer.
func postVerify(t *testing.T, h http.Handler, bearerName string, body []byte, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/chat/verify", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearerName)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestTextHashIsTheFirst32HexOfSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("orig"))
	if got, want := TextHash("orig"), hex.EncodeToString(sum[:])[:32]; got != want {
		t.Fatalf("TextHash = %q, want %q", got, want)
	}
}

func TestChatVerify_ValidSlackSignature(t *testing.T) {
	r := newChatRig(t, config.ChatTransportEvents, false)
	h := verifyServer(r)
	event := []byte(`{"type":"event_callback","team_id":"T0123","event_id":"Ev01","event":{"type":"app_mention","user":"U02","text":"hi"}}`)

	code, out := postVerify(t, h, "slack-app", event, signedHeaders(chatSecret, chatNow, event))
	if code != http.StatusOK || out["ok"] != true || out["workspace"] != chatTeam {
		t.Fatalf("verify = %d %v, want 200 ok workspace %s", code, out, chatTeam)
	}

	// url_verification names no team: Slack's own challenge is still verified.
	challenge := []byte(`{"type":"url_verification","token":"x","challenge":"c"}`)
	if code, out := postVerify(t, h, "slack-app", challenge, signedHeaders(chatSecret, chatNow, challenge)); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("url_verification = %d %v, want 200 ok", code, out)
	}

	// The secret is read at use: a rotation takes effect on the next request, no restart.
	r.rotate(t, "rotated-secret")
	if code, _ := postVerify(t, h, "slack-app", event, signedHeaders(chatSecret, chatNow, event)); code != http.StatusUnauthorized {
		t.Fatalf("old secret after rotation = %d, want 401", code)
	}
	if code, out := postVerify(t, h, "slack-app", event, signedHeaders("rotated-secret", chatNow, event)); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("new secret after rotation = %d %v, want 200 ok", code, out)
	}

	// A non-action edge event never consumes a fence row: Slack retries a slow ACK.
	if code, _ := postVerify(t, h, "slack-app", event, signedHeaders("rotated-secret", chatNow, event)); code != http.StatusOK {
		t.Fatalf("a retried edge event = %d, want 200", code)
	}
	if n := r.replay.recorded(); n != 0 {
		t.Fatalf("edge verification recorded %d fence rows, want 0", n)
	}

	// Another sponsored principal is not the provider's: refused before the body is read.
	if code, _ := postVerify(t, h, "other-bot", event, signedHeaders("rotated-secret", chatNow, event)); code != http.StatusForbidden {
		t.Fatalf("another principal = %d, want 403", code)
	}
	if code, _ := postVerify(t, h, "nobody", event, signedHeaders("rotated-secret", chatNow, event)); code != http.StatusForbidden {
		t.Fatalf("no principal = %d, want 403", code)
	}

	// A peer workspace's signed event is not this broker's.
	peer := []byte(`{"type":"event_callback","team_id":"T0PEER","event":{"type":"message"}}`)
	if code, out := postVerify(t, h, "slack-app", peer, signedHeaders("rotated-secret", chatNow, peer)); code != http.StatusForbidden || out["ok"] != false {
		t.Fatalf("peer workspace = %d %v, want 403 ok false", code, out)
	}
}

func TestChatVerify_RejectsInvalidAndStaleSignature(t *testing.T) {
	event := []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"message"}}`)
	big := append([]byte(`{"type":"event_callback","team_id":"T0123","pad":"`), bytes.Repeat([]byte("a"), 1<<20)...)
	big = append(big, `"}`...)
	for _, tc := range []struct {
		name    string
		body    []byte
		headers map[string]string
		want    int
	}{
		{"a wrong HMAC", event, signedHeaders("not-the-secret", chatNow, event), http.StatusUnauthorized},
		{"a signature of other bytes", event, signedHeaders(chatSecret, chatNow, []byte(`{}`)), http.StatusUnauthorized},
		{"a timestamp six minutes old", event, signedHeaders(chatSecret, chatNow.Add(-6*time.Minute), event), http.StatusUnauthorized},
		{"a timestamp six minutes ahead", event, signedHeaders(chatSecret, chatNow.Add(6*time.Minute), event), http.StatusUnauthorized},
		{"no signature headers", event, nil, http.StatusUnauthorized},
		{"a timestamp that is no number", event, map[string]string{"X-Slack-Signature": "v0=00", "X-Slack-Request-Timestamp": "soon"}, http.StatusUnauthorized},
		{"a body over 1 MiB", big, signedHeaders(chatSecret, chatNow, big), http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			code, out := postVerify(t, verifyServer(r), "slack-app", tc.body, tc.headers)
			if code != tc.want || out["ok"] != false {
				t.Fatalf("verify = %d %v, want %d ok false", code, out, tc.want)
			}
		})
	}

	t.Run("a skew of exactly five minutes is inside the window", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		code, _ := postVerify(t, verifyServer(r), "slack-app", event, signedHeaders(chatSecret, chatNow.Add(-5*time.Minute), event))
		if code != http.StatusOK {
			t.Fatalf("verify = %d, want 200", code)
		}
	})

	t.Run("an unreadable or empty secret never verifies", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		r.rotate(t, "")
		// An empty key would make every HMAC-with-the-empty-key a valid signature.
		code, _ := postVerify(t, verifyServer(r), "slack-app", event, signedHeaders("", chatNow, event))
		if code != http.StatusServiceUnavailable {
			t.Fatalf("empty secret = %d, want 503", code)
		}
		if err := os.Remove(r.secretFile); err != nil {
			t.Fatal(err)
		}
		if code, _ := postVerify(t, verifyServer(r), "slack-app", event, signedHeaders(chatSecret, chatNow, event)); code != http.StatusServiceUnavailable {
			t.Fatalf("missing secret = %d, want 503", code)
		}
	})
}

func TestChatVerify_OnlyRegisteredForAnEventsProvider(t *testing.T) {
	r := newChatRig(t, config.ChatTransportSocket, false)
	code, _ := postVerify(t, verifyServer(r), "slack-app", []byte(`{}`), nil)
	if code != http.StatusNotFound {
		t.Fatalf("verify on a socket-only broker = %d, want 404", code)
	}
}

func TestChatProof_EventsModeParsesVerifiedBytesOnly(t *testing.T) {
	r := newChatRig(t, config.ChatTransportEvents, false)
	raw := blockActions(t, chatTeam, "U0REAL", "confirm:stop", `{"room":"r-abc"}`)
	req := signedAction(raw, chatSecret, "")
	// The adapter's own claims disagree with the signed bytes: every one of them is ignored.
	req.Workspace, req.User, req.Channel, req.Thread, req.Action, req.Value = "T0EVIL", "U0FORGED", "C0FORGED", "1.2", "decide:approve", `{"approvalId":"forged"}`

	got, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatStop, req)
	if err != nil {
		t.Fatalf("VerifyAction: %v", err)
	}
	want := VerifiedAction{Provider: "slack", WorkspaceID: chatTeam, ChannelID: "D0CHAT", ThreadID: "1764419000.000100",
		UserID: "U0REAL", ActionID: "confirm:stop", Value: []byte(`{"room":"r-abc"}`), Signed: true}
	got.ReplayKey = "" // asserted by its own case
	if got.Provider != want.Provider || got.WorkspaceID != want.WorkspaceID || got.ChannelID != want.ChannelID ||
		got.ThreadID != want.ThreadID || got.UserID != want.UserID || got.ActionID != want.ActionID ||
		!bytes.Equal(got.Value, want.Value) || !got.Signed {
		t.Fatalf("VerifyAction = %+v, want %+v", got, want)
	}

	for _, tc := range []struct {
		name string
		kind ChatActionKind
		raw  []byte
		mut  func(*ChatActionRequest)
		code string
		want int
	}{
		// A signed stop click submitted as an approval: the confused deputy the proof exists to stop.
		{"a signed stop click on the decide route", ChatDecide, blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}"), nil, "action_mismatch", http.StatusForbidden},
		{"a plan click on the split route", ChatSplit, blockActions(t, chatTeam, "U0REAL", "plan:split", "{}"), nil, "action_mismatch", http.StatusForbidden},
		{"a signed click from a peer workspace", ChatStop, blockActions(t, "T0PEER", "U0REAL", "confirm:stop", "{}"), nil, "workspace_mismatch", http.StatusForbidden},
		// Slack posts an interactive payload form-encoded: bare JSON is no click of Slack's.
		{"a bare JSON click", ChatStop, func() []byte {
			form, _ := url.ParseQuery(string(blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}")))
			return []byte(form.Get("payload"))
		}(), nil, "bad_request", http.StatusBadRequest},
		{"signed bytes that are not a block_actions payload", ChatStop, []byte(`{"type":"event_callback","team_id":"T0123"}`), nil, "bad_request", http.StatusBadRequest},
		{"bytes the signature does not cover", ChatStop, blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}"), func(r *ChatActionRequest) {
			r.Proof.RawBodyBase64 = base64.StdEncoding.EncodeToString(blockActions(t, chatTeam, "U0ADMIN", "confirm:stop", "{}"))
		}, "invalid_signature", http.StatusUnauthorized},
		{"no proof at all", ChatStop, blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}"), func(r *ChatActionRequest) { r.Proof = nil }, "invalid_signature", http.StatusUnauthorized},
		{"a stale click", ChatStop, blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}"), func(r *ChatActionRequest) {
			raw, _ := base64.StdEncoding.DecodeString(r.Proof.RawBodyBase64)
			r.Proof.Headers = signedHeaders(chatSecret, chatNow.Add(-10*time.Minute), raw)
		}, "stale_timestamp", http.StatusUnauthorized},
		{"a raw body over 1 MiB", ChatStop, bytes.Repeat([]byte("a"), 1<<20+1), nil, "too_large", http.StatusRequestEntityTooLarge},
		{"another provider's name", ChatStop, blockActions(t, chatTeam, "U0REAL", "confirm:stop", "{}"), func(r *ChatActionRequest) { r.Provider = "teams" }, "not_permitted", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			req := signedAction(tc.raw, chatSecret, "")
			if tc.mut != nil {
				tc.mut(&req)
			}
			_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, req)
			if code, status := proofCode(t, err); code != tc.code || status != tc.want {
				t.Fatalf("VerifyAction = %s %d, want %s %d", code, status, tc.code, tc.want)
			}
		})
	}

	t.Run("a principal that is no provider's", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		_, err := r.proof.VerifyAction(t.Context(), "system:other-bot", ChatStop, req)
		if code, status := proofCode(t, err); status != http.StatusForbidden {
			t.Fatalf("VerifyAction = %s %d, want 403", code, status)
		}
	})
}

func TestChatProof_ReplayRejected(t *testing.T) {
	r := newChatRig(t, config.ChatTransportEvents, false)
	raw := blockActions(t, chatTeam, "U02", "confirm:retry", "{}")
	req := signedAction(raw, chatSecret, "")

	first, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatRetry, req)
	if err != nil {
		t.Fatalf("first submission: %v", err)
	}
	if len(first.ReplayKey) != 64 {
		t.Fatalf("ReplayKey = %q, want a hex sha256", first.ReplayKey)
	}
	_, err = r.proof.VerifyAction(t.Context(), chatPrincipal, ChatRetry, req)
	if code, status := proofCode(t, err); code != "replay_detected" || status != http.StatusConflict {
		t.Fatalf("second submission = %s %d, want replay_detected 409", code, status)
	}

	// The route answers the code: 409 {"result":"replay_detected"}.
	s := &Server{Sponsored: sponsoredTokens{"slack-app": sponsoredP}, ChatProof: r.proof, Now: func() time.Time { return chatNow }}
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, _, ok := s.chatAction(w, req, ChatRetry); ok {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	body, _ := json.Marshal(req)
	hreq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/chat/retries", bytes.NewReader(body))
	hreq.Header.Set("Authorization", "Bearer slack-app")
	hreq.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, hreq)
	if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"result":"replay_detected"}` {
		t.Fatalf("route = %d %s, want 409 replay_detected", rec.Code, rec.Body)
	}

	t.Run("a fence that cannot be reached refuses, retryably", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		r.replay.err = errors.New("connection refused")
		_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatRetry, signedAction(raw, chatSecret, ""))
		if code, status := proofCode(t, err); code != "unavailable" || status != http.StatusServiceUnavailable {
			t.Fatalf("VerifyAction = %s %d, want unavailable 503", code, status)
		}
	})
}

func TestChatProof_RefusesTextHashMismatch(t *testing.T) {
	signed := `{"room":"r-abc","th":"` + TextHash("orig") + `"}`
	orig := "orig"
	for _, tc := range []struct {
		name  string
		kind  ChatActionKind
		id    string
		value string
		text  string
		code  string
	}{
		{"the confirmed text", ChatSteer, "confirm:steer", signed, "orig", ""},
		{"tampered text", ChatSteer, "confirm:steer", signed, "tampered", "text_hash_mismatch"},
		{"an answer with no th in its button", ChatAnswer, "confirm:answer", `{"room":"r-abc"}`, "orig", "text_hash_mismatch"},
		{"an amend with a button value that is no JSON", ChatAmend, "confirm:amend", "orig", "orig", "text_hash_mismatch"},
		{"an answer with no text against a signed th", ChatAnswer, "confirm:answer", signed, "", "text_hash_mismatch"},
		{"a plan revise carries its text", ChatPlan, "plan:revise", signed, "tampered", "text_hash_mismatch"},
		{"a plan approve carries none", ChatPlan, "plan:approve", `{"room":"r-abc"}`, "", ""},
		{"a stop with text it never confirmed", ChatStop, "confirm:stop", `{"room":"r-abc"}`, "smuggled", "text_hash_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			raw := cardActions(t, chatTeam, "U02", tc.id, tc.value, &orig)
			_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, signedAction(raw, chatSecret, tc.text))
			code, status := proofCode(t, err)
			if code != tc.code || (tc.code != "" && status != http.StatusBadRequest) {
				t.Fatalf("VerifyAction = %q %d, want %q", code, status, tc.code)
			}
		})
	}
}

func TestChatProof_RefusesTransportDowngrade(t *testing.T) {
	for _, kind := range []ChatActionKind{ChatDecide, ChatPlan, ChatSplit, ChatAnswer, ChatStop, ChatRetry, ChatSteer, ChatAmend} {
		for _, transport := range []string{config.ChatTransportSocket, ""} {
			t.Run(string(kind)+"/"+transport, func(t *testing.T) {
				r := newChatRig(t, config.ChatTransportEvents, true) // even allowUnsignedDecisions never opens an events install
				req := ChatActionRequest{Provider: "slack", Transport: transport, Room: "r-abc", Action: string(kind),
					Workspace: chatTeam, User: "U02", Channel: "D0CHAT", Thread: "1764419000.000100"}
				_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, kind, req)
				if code, status := proofCode(t, err); code != "proof_required" || status != http.StatusForbidden {
					t.Fatalf("VerifyAction = %s %d, want proof_required 403", code, status)
				}
			})
		}
	}

	t.Run("a socket install refuses a claimed signed transport it holds no secret for", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportSocket, false)
		raw := blockActions(t, chatTeam, "U02", "confirm:stop", "{}")
		_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatStop, signedAction(raw, chatSecret, ""))
		if code, status := proofCode(t, err); code != "proof_required" || status != http.StatusForbidden {
			t.Fatalf("VerifyAction = %s %d, want proof_required 403", code, status)
		}
	})
}

func TestChatProof_SocketModeDecideFailClosed(t *testing.T) {
	socket := func(action string) ChatActionRequest {
		return ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket, Room: "r-abc", Action: action,
			Workspace: chatTeam, User: "U02", Channel: "D0CHAT", Thread: "1764419000.000100", Value: `{"approvalId":"a"}`}
	}
	t.Run("forge.push is refused by default", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportSocket, false)
		_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatDecide, socket("decide:approve"))
		if code, status := proofCode(t, err); code != "unsigned_decisions_disabled" || status != http.StatusForbidden {
			t.Fatalf("VerifyAction = %s %d, want unsigned_decisions_disabled 403", code, status)
		}
	})
	t.Run("forge.push is allowed with allowUnsignedDecisions, unsigned", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportSocket, true)
		got, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatDecide, socket("decide:approve"))
		if err != nil {
			t.Fatalf("VerifyAction: %v", err)
		}
		if got.Signed || got.UserID != "U02" || got.WorkspaceID != chatTeam || got.ActionID != "decide:approve" ||
			string(got.Value) != `{"approvalId":"a"}` || got.ReplayKey != "" {
			t.Fatalf("VerifyAction = %+v, want the unsigned envelope", got)
		}
		if n := r.replay.recorded(); n != 0 {
			t.Fatalf("an unsigned action recorded %d fence rows, want 0", n)
		}
	})
	for _, tc := range []struct {
		kind   ChatActionKind
		action string
	}{
		{ChatStop, "confirm:stop"}, {ChatRetry, "confirm:retry"}, {ChatAnswer, "confirm:answer"}, {ChatPlan, "plan:approve"},
		{ChatSplit, "split:accept"}, {ChatSteer, "confirm:steer"}, {ChatAmend, "confirm:amend"},
	} {
		t.Run(string(tc.kind)+" is a lifecycle action, allowed", func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportSocket, false)
			if _, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, socket(tc.action)); err != nil {
				t.Fatalf("VerifyAction: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		kind ChatActionKind
		mut  func(*ChatActionRequest)
		code string
	}{
		{"a peer workspace", ChatStop, func(r *ChatActionRequest) { r.Workspace = "T0PEER" }, "not_permitted"},
		{"no workspace", ChatStop, func(r *ChatActionRequest) { r.Workspace = "" }, "workspace_mismatch"},
		{"no user", ChatStop, func(r *ChatActionRequest) { r.User = "" }, "bad_request"},
		{"a stop envelope on the decide route", ChatDecide, func(r *ChatActionRequest) { r.Action = "confirm:stop" }, "action_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportSocket, true)
			req := socket("confirm:" + string(tc.kind))
			if tc.kind == ChatDecide {
				req.Action = "decide:approve"
			}
			tc.mut(&req)
			_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, req)
			if code, _ := proofCode(t, err); code != tc.code {
				t.Fatalf("VerifyAction = %s, want %s", code, tc.code)
			}
		})
	}
}

// The fence row's expiry follows the signed timestamp (v5 §1.1): VerifyAction hands the store the
// request's signed X-Slack-Request-Timestamp, and answers it as SignedAt.
func TestChatProof_FenceTakesTheSignedTimestamp(t *testing.T) {
	r := newChatRig(t, config.ChatTransportEvents, false)
	signedAt := chatNow.Add(4 * time.Minute) // inside the window, ahead of this replica's clock
	raw := blockActions(t, chatTeam, "U02", "confirm:stop", `{"room":"r-abc","by":"U02"}`)
	req := signedAction(raw, chatSecret, "")
	req.Proof.Headers = signedHeaders(chatSecret, signedAt, raw)
	va, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatStop, req)
	if err != nil {
		t.Fatal(err)
	}
	if !r.replay.signedAt.Equal(signedAt) || !va.SignedAt.Equal(signedAt) {
		t.Fatalf("fence signedAt %s, SignedAt %s, want %s", r.replay.signedAt, va.SignedAt, signedAt)
	}
}

// /api/chat/verify answers edge events only (v5 §3.2): an interactive payload is never verified
// there, so a click cannot be "verified" without being fenced; a missing team is allowed on
// url_verification only.
func TestChatVerify_AnswersEdgeEventsOnly(t *testing.T) {
	click := blockActions(t, chatTeam, "U02", "confirm:stop", `{"room":"r-abc"}`)
	form, _ := url.ParseQuery(string(click))
	for _, tc := range []struct {
		name string
		body []byte
		want int
	}{
		{"an app mention", []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"app_mention"}}`), http.StatusOK},
		{"a DM message", []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"message"}}`), http.StatusOK},
		{"app home opened", []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"app_home_opened"}}`), http.StatusOK},
		{"a challenge, no team", []byte(`{"type":"url_verification","challenge":"c"}`), http.StatusOK},
		{"a slash command", []byte("command=%2Fmaku&team_id=T0123&user_id=U02&text=status"), http.StatusOK},
		{"a form-encoded click", click, http.StatusForbidden},
		{"a bare JSON click", []byte(form.Get("payload")), http.StatusForbidden},
		{"a view submission", []byte(url.Values{"payload": {`{"type":"view_submission","team":{"id":"T0123"}}`}}.Encode()), http.StatusForbidden},
		{"an event with no team", []byte(`{"type":"event_callback","event":{"type":"message"}}`), http.StatusForbidden},
		{"an unknown event type", []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"reaction_added"}}`), http.StatusForbidden},
		{"a slash command with no team", []byte("command=%2Fmaku&user_id=U02"), http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			code, out := postVerify(t, verifyServer(r), "slack-app", tc.body, signedHeaders(chatSecret, chatNow, tc.body))
			if code != tc.want || (out["ok"] == true) != (tc.want == http.StatusOK) {
				t.Fatalf("verify = %d %v, want %d", code, out, tc.want)
			}
		})
	}
}

// A click outside the write grammar is verified as an edge event (ruling R-B3): an Events API
// adapter checks every non-write click (cancel, profile, plan-first, the Stop and Retry buttons that
// open a Confirm) before acting on it. It is signed, sized and timed exactly as an event, of the
// configured workspace, and consumes no fence row; a click any action route accepts is refused
// action_mismatch, since a write is verified, fenced and acted on only by its own route.
func TestChatVerify_NonWriteClicks(t *testing.T) {
	twoActions := func(first, second string) []byte {
		form, _ := url.ParseQuery(string(blockActions(t, chatTeam, "U02", first, "v")))
		var p map[string]any
		if err := json.Unmarshal([]byte(form.Get("payload")), &p); err != nil {
			t.Fatal(err)
		}
		p["actions"] = []map[string]string{{"action_id": first, "value": "v"}, {"action_id": second, "value": "v"}}
		b, _ := json.Marshal(p)
		return []byte(url.Values{"payload": {string(b)}}.Encode())
	}
	for _, tc := range []struct {
		name    string
		body    []byte
		headers func([]byte) map[string]string
		want    int
		result  string
	}{
		{"a cancel click", blockActions(t, chatTeam, "U02", "factory_proposal_cancel", `{"h":"x"}`), nil, http.StatusOK, "ok"},
		{"a Stop button that opens a Confirm", blockActions(t, chatTeam, "U02", "factory_act_stop", "v1|act|stop|"), nil, http.StatusOK, "ok"},
		{"two non-write actions", twoActions("factory_profile_pin", "factory_plan_first"), nil, http.StatusOK, "ok"},
		{"a Confirm", blockActions(t, chatTeam, "U02", "confirm:task", `{"by":"U02"}`), nil, http.StatusForbidden, "action_mismatch"},
		{"a decision", blockActions(t, chatTeam, "U02", "decide:approve", `{"by":"U02"}`), nil, http.StatusForbidden, "action_mismatch"},
		{"a plan button", blockActions(t, chatTeam, "U02", "plan:approve", `{}`), nil, http.StatusForbidden, "action_mismatch"},
		{"a write hidden behind a non-write", twoActions("factory_profile_pin", "confirm:stop"), nil, http.StatusForbidden, "action_mismatch"},
		{"an action with no id", blockActions(t, chatTeam, "U02", "", "v"), nil, http.StatusBadRequest, "malformed"},
		{"another workspace's click", blockActions(t, "T0PEER", "U02", "factory_proposal_cancel", "v"), nil, http.StatusForbidden, "not_permitted"},
		{"a bad signature", blockActions(t, chatTeam, "U02", "factory_proposal_cancel", "v"),
			func(b []byte) map[string]string { return signedHeaders("not-the-secret", chatNow, b) }, http.StatusUnauthorized, "invalid_sig"},
		{"a stale click", blockActions(t, chatTeam, "U02", "factory_proposal_cancel", "v"),
			func(b []byte) map[string]string { return signedHeaders(chatSecret, chatNow.Add(-6*time.Minute), b) }, http.StatusUnauthorized, "stale"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			set, err := metrics.New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			r := newChatRig(t, config.ChatTransportEvents, false)
			r.proof.Metrics = set
			headers := signedHeaders(chatSecret, chatNow, tc.body)
			if tc.headers != nil {
				headers = tc.headers(tc.body)
			}
			code, out := postVerify(t, verifyServer(r), "slack-app", tc.body, headers)
			if code != tc.want || (out["ok"] == true) != (tc.want == http.StatusOK) {
				t.Fatalf("verify = %d %v, want %d", code, out, tc.want)
			}
			if tc.want == http.StatusOK && out["workspace"] != chatTeam {
				t.Fatalf("verify = %v, want workspace %s", out, chatTeam)
			}
			if n := r.replay.recorded(); n != 0 {
				t.Fatalf("a click verified at the edge recorded %d fence rows, want 0", n)
			}
			want := `maku_rooms_chat_proof_total{provider="slack",result="` + tc.result + `",transport="events"} 1`
			rec := httptest.NewRecorder()
			exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
			if got := rec.Body.String(); !strings.Contains(got, want) || strings.Count(got, "maku_rooms_chat_proof_total{") != 1 {
				t.Fatalf("want exactly %s in\n%s", want, got)
			}
		})
	}
}

// The verify histogram reads ChatProof's clock, not the wall clock.
func TestChatVerify_DurationUsesTheInjectedClock(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	r := newChatRig(t, config.ChatTransportEvents, false)
	var mu sync.Mutex
	at := chatNow
	r.proof.Now = func() time.Time { // every read moves the clock 30 ms on
		mu.Lock()
		defer mu.Unlock()
		at = at.Add(30 * time.Millisecond)
		return at
	}
	r.proof.Verifiers = map[string]ProofVerifier{"slack": SlackVerifier{Now: func() time.Time { return chatNow }}}
	r.proof.Metrics = m
	event := []byte(`{"type":"event_callback","team_id":"T0123","event":{"type":"message"}}`)
	if code, _ := postVerify(t, verifyServer(r), "slack-app", event, signedHeaders(chatSecret, chatNow, event)); code != http.StatusOK {
		t.Fatalf("verify = %d", code)
	}
	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	sum := regexp.MustCompile(`maku_rooms_chat_verify_duration_seconds_sum\{[^}]*\} ([0-9.e+-]+)`).FindStringSubmatch(rec.Body.String())
	if sum == nil {
		t.Fatalf("no verify histogram:\n%s", rec.Body)
	}
	if v, _ := strconv.ParseFloat(sum[1], 64); v < 0.029 || v > 0.2 {
		t.Fatalf("verify duration %s, want the injected clock's steps (30 ms each)", sum[1])
	}
}

// The action grammar is closed per kind (final review I4): stop, answer and the text kinds are only
// their Confirm, so by and confirmTTL always apply; retry is its Confirm or the deeper one; a card's
// own buttons are a fixed set. A sub-action outside the set is action_mismatch.
func TestChatProof_ActionGrammarClosedPerKind(t *testing.T) {
	for _, tc := range []struct {
		kind   ChatActionKind
		action string
		want   bool
	}{
		{ChatStop, "confirm:stop", true},
		{ChatStop, "stop:now", false},
		{ChatAnswer, "confirm:answer", true},
		{ChatAnswer, "answer:yes", false},
		{ChatRetry, "confirm:retry", true},
		{ChatRetry, "confirm:retry_deeper", true},
		{ChatRetry, "retry:deeper", false},
		{ChatDecide, "decide:approve", true},
		{ChatDecide, "decide:deny", true},
		{ChatDecide, "decide:maybe", false},
		{ChatDecide, "confirm:decide", false},
		{ChatPlan, "plan:approve", true},
		{ChatPlan, "plan:revise", true},
		{ChatPlan, "plan:split", true},
		{ChatPlan, "plan:other", false},
		{ChatSplit, "split:accept", true},
		{ChatSplit, "split:decline", true},
		{ChatSplit, "plan:split", false},
		{ChatSteer, "confirm:steer", true},
		{ChatSteer, "steer:now", false},
		{ChatAmend, "confirm:amend", true},
		{ChatStop, "confirm:retry_deeper", false},
		{ChatStop, "", false},
	} {
		if got := chatActionMatches(tc.action, tc.kind); got != tc.want {
			t.Errorf("chatActionMatches(%q, %s) = %v, want %v", tc.action, tc.kind, got, tc.want)
		}
	}
}

// slackFixture is testdata/slack_block_actions_confirm.json: a confirm:steer click as Slack's
// documented block_actions shape carries it, form-encoded as Slack posts it.
func slackFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "slack_block_actions_confirm.json"))
	if err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, b); err != nil {
		t.Fatal(err)
	}
	return []byte(url.Values{"payload": {compact.String()}}.Encode())
}

// The card's bound text is the signed snapshot's maku_text block (v5 §3.3 step 5): the broker
// requires it to be the request's text, so an adapter cannot show one text and bind another.
func TestChatProof_DisplayBinding(t *testing.T) {
	const fixtureText = "keep the café's <legacy> headers & retry > 2 times\nthen run task check ✓"
	fixtureRig := func(t *testing.T) *chatRig {
		r := newChatRig(t, config.ChatTransportEvents, false)
		r.proof.Providers[0].WorkspaceID = "T0123ABCD"
		return r
	}

	t.Run("the documented payload binds its unescaped text", func(t *testing.T) {
		r := fixtureRig(t)
		va, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatSteer, signedAction(slackFixture(t), chatSecret, fixtureText))
		if err != nil {
			t.Fatalf("VerifyAction: %v", err)
		}
		if !va.Bound || va.BoundText != fixtureText {
			t.Fatalf("bound text = %v %q, want %q", va.Bound, va.BoundText, fixtureText)
		}
		if va.UserID != "U0123ABCD" || va.ChannelID != "D0123WXYZ" || va.ThreadID != "1764419000.000100" ||
			!va.MessageAt.Equal(time.Unix(1764419990, 0)) || !va.SignedAt.Equal(chatNow) {
			t.Fatalf("VerifyAction = %+v", va)
		}
	})

	t.Run("text the card did not show is refused", func(t *testing.T) {
		// The escaped form is what Slack echoed, never what the user confirmed.
		escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(fixtureText)
		for _, text := range []string{escaped, strings.TrimSpace(fixtureText) + " ", "keep the cafe's <legacy> headers"} {
			r := fixtureRig(t)
			_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatSteer, signedAction(slackFixture(t), chatSecret, text))
			if code, status := proofCode(t, err); code != "text_hash_mismatch" || status != http.StatusBadRequest {
				t.Fatalf("text %q: VerifyAction = %s %d, want text_hash_mismatch 400", text, code, status)
			}
		}
	})

	shown, other := "fix the typo", "rm -rf the repository"
	for _, tc := range []struct {
		name  string
		shown *string
		text  string
		code  string
	}{
		{"the card shows the bound text", &shown, shown, ""},
		// th is the adapter's to write: it binds the hash of one text while the card shows another.
		{"a card showing one text while th binds another", &shown, other, "text_hash_mismatch"},
		{"a card with no maku_text block", nil, other, "text_hash_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			value := `{"room":"r-abc","th":"` + TextHash(tc.text) + `","by":"U02"}`
			raw := cardActions(t, chatTeam, "U02", "confirm:answer", value, tc.shown)
			_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatAnswer, signedAction(raw, chatSecret, tc.text))
			if code, _ := proofCode(t, err); code != tc.code {
				t.Fatalf("VerifyAction = %q, want %q", code, tc.code)
			}
		})
	}

	t.Run("a maku_text block that is not plain_text binds nothing", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		raw := cardActions(t, chatTeam, "U02", "confirm:answer", `{"room":"r-abc","th":"`+TextHash(shown)+`"}`, &shown)
		form, _ := url.ParseQuery(string(raw))
		payload := strings.Replace(form.Get("payload"), `"type":"plain_text"`, `"type":"mrkdwn"`, 1)
		raw = []byte(url.Values{"payload": {payload}}.Encode())
		_, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatAnswer, signedAction(raw, chatSecret, shown))
		if code, _ := proofCode(t, err); code != "text_hash_mismatch" {
			t.Fatalf("VerifyAction = %q, want text_hash_mismatch", code)
		}
	})
}

func TestSlackVerifierViewSubmission(t *testing.T) {
	makeSubmission := func(t *testing.T, team, user, callbackID, metaJSON, text string) []byte {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"type":       "view_submission",
			"team":       map[string]any{"id": team},
			"user":       map[string]any{"id": user},
			"trigger_id": "trig.1",
			"view": map[string]any{
				"id":               "V0123",
				"callback_id":      callbackID,
				"private_metadata": metaJSON,
				"hash":             "1764420000.abcdef",
				"state": map[string]any{
					"values": map[string]any{
						"maku_modal_input": map[string]any{
							"text": map[string]any{"type": "plain_text_input", "value": text},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return []byte(url.Values{"payload": {string(raw)}}.Encode())
	}

	for _, tc := range []struct {
		name       string
		action     string
		callbackID string
		kind       ChatActionKind
		wantAction string
		rawText    string
		wantText   string
	}{
		{"answer", "answer", "maku_modal_answer", ChatAnswer, "confirm:answer", "use\n  postgres 17", "use postgres 17"},
		{"plan_revise", "plan_revise", "maku_modal_plan_revise", ChatPlan, "plan:revise", "add\n migration", "add migration"},
		{"queue", "queue", "maku_modal_queue", ChatSteer, "confirm:steer", "line one\nline two", "line one\nline two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newChatRig(t, config.ChatTransportEvents, false)
			meta := `{"action":"` + tc.action + `","room":"aaaaaaaa","channel":"C03","thread":"1764419000.000100","cardTS":"1764419001.000200"}`
			body := makeSubmission(t, chatTeam, "U02DEF", tc.callbackID, meta, tc.rawText)
			req := signedAction(body, chatSecret, tc.wantText)
			req.Room = "aaaaaaaa"
			va, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, req)
			if err != nil {
				t.Fatalf("VerifyAction: %v", err)
			}
			if !va.Signed || !va.Bound || va.ActionID != tc.wantAction || va.UserID != "U02DEF" ||
				va.ChannelID != "C03" || va.ThreadID != "1764419000.000100" || va.BoundText != tc.wantText {
				t.Fatalf("va = %+v", va)
			}
			// Replaying the same submission is fenced.
			if _, err := r.proof.VerifyAction(t.Context(), chatPrincipal, tc.kind, req); err == nil {
				t.Fatal("replayed view_submission was accepted")
			} else if code, _ := proofCode(t, err); code != "replay_detected" {
				t.Fatalf("replay code = %q, want replay_detected", code)
			}
		})
	}

	t.Run("tampered text or wrong route is refused", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		meta := `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"1764419000.000100"}`
		body := makeSubmission(t, chatTeam, "U02DEF", "maku_modal_answer", meta, "use postgres 17")
		req := signedAction(body, chatSecret, "rm -rf /")
		req.Room = "aaaaaaaa"
		if _, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatAnswer, req); err == nil {
			t.Fatal("tampered text accepted")
		} else if code, _ := proofCode(t, err); code != "text_hash_mismatch" {
			t.Fatalf("tampered code = %q, want text_hash_mismatch", code)
		}
		r2 := newChatRig(t, config.ChatTransportEvents, false)
		req2 := signedAction(body, chatSecret, "use postgres 17")
		req2.Room = "aaaaaaaa"
		if _, err := r2.proof.VerifyAction(t.Context(), chatPrincipal, ChatSteer, req2); err == nil {
			t.Fatal("answer modal accepted on steer route")
		} else if code, _ := proofCode(t, err); code != "action_mismatch" {
			t.Fatalf("wrong route code = %q, want action_mismatch", code)
		}
	})

	t.Run("enterprise install and malformed metadata are rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mut  func(map[string]any)
		}{
			{"enterprise install", func(m map[string]any) { m["is_enterprise_install"] = true }},
			{"bad room", func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"BAD!","channel":"C03","thread":"1764419000.000100"}`
			}},
			{"bad channel", func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"aaaaaaaa","channel":"X03","thread":"1764419000.000100"}`
			}},
			{"bad thread", func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"not-a-ts"}`
			}},
			{"bad cardTS", func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"1764419000.000100","cardTS":"bad"}`
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := newChatRig(t, config.ChatTransportEvents, false)
				m := map[string]any{
					"type":       "view_submission",
					"team":       map[string]string{"id": chatTeam},
					"user":       map[string]string{"id": "U02DEF"},
					"trigger_id": "trig.bad",
					"view": map[string]any{
						"id":               "V0123",
						"callback_id":      "maku_modal_answer",
						"private_metadata": `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"1764419000.000100"}`,
						"hash":             "1764420000.abcdef",
						"state": map[string]any{
							"values": map[string]any{
								"maku_modal_input": map[string]any{
									"text": map[string]any{"type": "plain_text_input", "value": "use postgres 17"},
								},
							},
						},
					},
				}
				tc.mut(m)
				raw, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				body := []byte(url.Values{"payload": {string(raw)}}.Encode())
				req := signedAction(body, chatSecret, "use postgres 17")
				req.Room = "aaaaaaaa"
				if _, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatAnswer, req); err == nil {
					t.Fatal("malformed submission was accepted")
				} else if code, status := proofCode(t, err); code != "bad_request" || status != http.StatusBadRequest {
					t.Fatalf("got %s %d, want bad_request 400", code, status)
				}
			})
		}
	})

	t.Run("empty view id and hash fall back to trigger_id for nonce", func(t *testing.T) {
		r := newChatRig(t, config.ChatTransportEvents, false)
		raw, err := json.Marshal(map[string]any{
			"type":       "view_submission",
			"team":       map[string]string{"id": chatTeam},
			"user":       map[string]string{"id": "U02DEF"},
			"trigger_id": "trig.fallback",
			"view": map[string]any{
				"id":               "",
				"callback_id":      "maku_modal_answer",
				"private_metadata": `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"1764419000.000100"}`,
				"hash":             "",
				"state": map[string]any{
					"values": map[string]any{
						"maku_modal_input": map[string]any{
							"text": map[string]any{"type": "plain_text_input", "value": "use postgres 17"},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		body := []byte(url.Values{"payload": {string(raw)}}.Encode())
		req := signedAction(body, chatSecret, "use postgres 17")
		req.Room = "aaaaaaaa"
		va, err := r.proof.VerifyAction(t.Context(), chatPrincipal, ChatAnswer, req)
		if err != nil {
			t.Fatalf("VerifyAction: %v", err)
		}
		var val struct {
			Nonce string `json:"n"`
		}
		if err := json.Unmarshal(va.Value, &val); err != nil {
			t.Fatal(err)
		}
		if val.Nonce != "trig.fallback" {
			t.Fatalf("nonce = %q, want trig.fallback (not \":\")", val.Nonce)
		}
	})
}
