// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/metrics"
)

// rooms_chat_proof_total counts each chat request once, with the refusal that ended it: a route's
// own refusal after a passing VerifyAction (target_mismatch here) is that result, not ok, and a
// room binding refused at its first write is thread_conflict.
func TestChatProofMetric_CountsRouteRefusalsOnce(t *testing.T) {
	t.Run("a signed click bound to another room", func(t *testing.T) {
		exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
		if err != nil {
			t.Fatal(err)
		}
		m, err := metrics.New(exp.Meter())
		if err != nil {
			t.Fatal(err)
		}
		rig := newChatRig(t, config.ChatTransportEvents, false)
		rig.proof.Metrics = m
		s := &Server{Sponsored: sponsoredTokens{"slack-app": sponsoredP}, ChatProof: rig.proof, Now: func() time.Time { return chatNow }}
		req := signedAction(blockActions(t, chatTeam, "U02", "confirm:stop", `{"room":"r-other","by":"U02"}`), chatSecret, "")
		body, _ := json.Marshal(req)
		hreq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, chatStopPath, bytes.NewReader(body))
		hreq.Header.Set("Authorization", "Bearer slack-app")
		hreq.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.chatActRoute(ChatStop)(rec, hreq)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("route = %d %s, want 403 target_mismatch", rec.Code, rec.Body)
		}
		got := scrape(t, env{exp: exp})
		if !strings.Contains(got, `maku_rooms_chat_proof_total{provider="slack",result="target_mismatch",transport="events"} 1`) {
			t.Fatalf("no target_mismatch count:\n%s", got)
		}
		if strings.Contains(got, `result="ok"`) {
			t.Fatalf("a refused request also counted ok:\n%s", got)
		}
	})
	t.Run("a room bound to another thread", func(t *testing.T) {
		threads := &memThreads{}
		withMetrics := func(s *Server, _ *fanout.Hub, _ *hubView) { s.ChatProof.Metrics = s.Metrics }
		e := setup(t, withSponsored(sponsoredP), chatThreadsOn(threads), withMetrics)
		if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", dmThread); got != http.StatusOK {
			t.Fatalf("put: %d %v", got, out)
		}
		if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", strings.Replace(dmThread, "1764419000.000100", "1764419999.000100", 1)); got != http.StatusConflict {
			t.Fatalf("rebind: %d, want 409", got)
		}
		if got := scrape(t, e); !strings.Contains(got, `maku_rooms_chat_proof_total{provider="slack",result="thread_conflict",transport="socket"} 1`) {
			t.Fatalf("no thread_conflict count:\n%s", got)
		}
	})
}

// A successful signed action counts exactly one ok: VerifyAction counts no success, and the route's
// settle adds the one count with its answer. A replay of it is one replay, never a second ok.
func TestChatProofMetric_OneOkPerSignedAction(t *testing.T) {
	links := chatLinkTable{"slack/" + slackTeam + "/U02": "own"}
	_, tasks := newFakeFactoryActs(t, "stopped")
	rig := newChatRig(t, config.ChatTransportEvents, false)
	withMetrics := func(s *Server, _ *fanout.Hub, _ *hubView) { s.ChatProof.Metrics = s.Metrics }
	e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, tasks, nil), withMetrics)
	click := signedClick(t, "U02", "confirm:stop", mustJSON(t, map[string]string{"room": roomID, "by": "U02"}), roomID, "")
	if got, res := chatPost(t, e, chatStopPath, click); got != http.StatusOK || res != "stopped" {
		t.Fatalf("signed stop: %d %s", got, res)
	}
	if got, res := chatPost(t, e, chatStopPath, click); got != http.StatusConflict || res != "replay_detected" {
		t.Fatalf("replay: %d %s", got, res)
	}
	got := scrape(t, e)
	for _, want := range []string{
		`maku_rooms_chat_proof_total{provider="slack",result="ok",transport="events"} 1`,
		`maku_rooms_chat_proof_total{provider="slack",result="replay",transport="events"} 1`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Fatalf("missing %s:\n%s", want, got)
		}
	}
}
