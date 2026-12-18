// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
)

type staticRuns []runwatch.Run

func (r staticRuns) InRoom(room string) []runwatch.Run {
	var out []runwatch.Run
	for _, run := range r {
		if run.Room == room {
			out = append(out, run)
		}
	}
	return out
}

func postResume(t *testing.T, e env, body string, h http.Header) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+"/api/rooms/"+roomID+"/resume", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.String()
}

func mustRedactor(t *testing.T) *redact.Redactor {
	t.Helper()
	r, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRoomResumeRecordsTakeoverWithoutMovingDriver(t *testing.T) {
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 1}}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Actor = &Actor{Log: log, Runs: s.Runs, Redactor: mustRedactor(t)}
	})

	h := header("own")
	h.Set("X-Test-Client", "maku-cli")
	code, body := postResume(t, e, `{"head":"a1b2c3d4e5f60000111122223333444455556666"}`, h)
	if code != http.StatusOK {
		t.Fatalf("POST /resume = %d: %s", code, body)
	}
	var got resumeResponse
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode: %v (%s)", err, body)
	}
	if got.Head != "a1b2c3d" {
		t.Fatalf("head = %q, want a1b2c3d", got.Head)
	}
	if got.Seq < 1 {
		t.Fatalf("seq = %d, want >= 1", got.Seq)
	}
	wantMsg := "Continued locally by " + got.Login + " at a1b2c3d."
	if got.Message != wantMsg {
		t.Fatalf("message = %q, want %q", got.Message, wantMsg)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.drafts) != 1 {
		t.Fatalf("appended %d drafts, want 1", len(log.drafts))
	}
	d := log.drafts[0]
	if d.Type != envelope.Message || d.Actor.ID != "human:own" {
		t.Fatalf("draft = %+v", d)
	}
	var mp envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &mp); err != nil {
		t.Fatal(err)
	}
	if mp.Delivery != envelope.DeliveryNone || mp.Text != wantMsg {
		t.Fatalf("payload = %+v", mp)
	}
	if len(log.reasons) != 0 || log.st.Driver != "system:factory" {
		t.Fatalf("driver moved: driver=%q reasons=%v (violates P18)", log.st.Driver, log.reasons)
	}
}

func TestRoomResumeRefusesLiveRun(t *testing.T) {
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 1}}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Runs = staticRuns{{ID: "run1", Room: roomID, Phase: "Running"}}
		s.Actor = &Actor{Log: log, Runs: s.Runs, Redactor: mustRedactor(t)}
	})

	code, body := postResume(t, e, `{"head":"a1b2c3d4e5f60000111122223333444455556666"}`, header("own"))
	if code != http.StatusConflict {
		t.Fatalf("POST /resume with live run = %d, want 409: %s", code, body)
	}
	if !strings.Contains(body, `"run_live"`) || !strings.Contains(body, "maku cancel "+roomID) {
		t.Fatalf("body = %s, want run_live and maku cancel hint", body)
	}
}

func TestRoomResumeRefusesBadHeadAndUnauthorized(t *testing.T) {
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 1}}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Actor = &Actor{Log: log, Runs: s.Runs, Redactor: mustRedactor(t)}
	})

	code, body := postResume(t, e, `{"head":"not-a-sha"}`, header("own"))
	if code != http.StatusBadRequest {
		t.Fatalf("bad head = %d, want 400: %s", code, body)
	}

	code, body = postResume(t, e, `{"head":"a1b2c3d"}`, header(""))
	if code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d, want 401: %s", code, body)
	}

	// Non-member (viewer) cannot chat -> 403 or 404.
	code, body = postResume(t, e, `{"head":"a1b2c3d"}`, header("stranger"))
	if code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("stranger = %d, want 403/404: %s", code, body)
	}
}
