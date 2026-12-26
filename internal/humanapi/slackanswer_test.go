// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
)

func answerPress(team, user, room, text string) ChatActionRequest {
	req := actPress("confirm:answer", team, user, room)
	req.Text = text
	return req
}

func TestSlackAnswerShapesCheckedBeforeAnyRead(t *testing.T) {
	ff, tasks := newFakeFactoryActs(t, "answered_restarted")
	links := &countingLinks{links: slackLinks(), err: errors.New("store must not be read")}
	gh := slackGitHub()
	e := setup(t, withSponsored(sponsoredP, otherBot), slackActsRig(t, links, gh, tasks),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms, s.ChatAct.Rooms = brokenRooms{}, brokenRooms{}
		})

	good, err := json.Marshal(answerPress(slackTeam, "U02", roomID, "use task check"))
	if err != nil {
		t.Fatal(err)
	}

	for name, h := range map[string]http.Header{
		"another sponsored principal": bearer("other-bot"),
		"human web session":           header("own"),
	} {
		code, out := postAct(t, e, chatAnswerPath, h, string(good))
		if code != http.StatusForbidden || strings.Contains(out, `"result"`) {
			t.Fatalf("%s: %d %q, want 403 without result", name, code, out)
		}
	}

	for name, body := range map[string]string{
		"blank text":          mustJSON(t, answerPress(slackTeam, "U02", roomID, "   ")),
		"text over 2 KiB":     mustJSON(t, answerPress(slackTeam, "U02", roomID, strings.Repeat("a", 2049))),
		"login field in body": strings.TrimSuffix(string(good), "}") + `,"login":"Smana"}`,
	} {
		t.Run(name, func(t *testing.T) {
			status, raw := postAct(t, e, chatAnswerPath, bearer("slack-app"), body)
			if got, res := answerOf(t, status, raw); got != http.StatusBadRequest || res != "bad_request" {
				t.Fatalf("%d %s, want 400 bad_request", got, res)
			}
		})
	}

	if links.count() != 0 || gh.checked() != 0 || len(ff.recorded()) != 0 {
		t.Fatalf("reads made on malformed calls: links=%d gh=%d factory=%d", links.count(), gh.checked(), len(ff.recorded()))
	}
}

func TestSlackAnswerForwardsOnBehalfOfAndText(t *testing.T) {
	ff, tasks := newFakeFactoryActs(t, "answered_restarted")
	links := &countingLinks{links: slackLinks()}
	gh := slackGitHub()
	e := setup(t, withSponsored(sponsoredP), slackActsRig(t, links, gh, tasks))

	got, res := chatPost(t, e, chatAnswerPath, answerPress(slackTeam, "U02", roomID, "use task check"))
	if got != http.StatusOK || res != "answered_restarted" {
		t.Fatalf("%d %s, want 200 answered_restarted", got, res)
	}
	calls := ff.recorded()
	if len(calls) != 1 || calls[0].path != "/v1/tasks/"+roomID+"/answers" || calls[0].onBehalfOf != "chat:slack:"+slackTeam+"/U02" {
		t.Fatalf("factory calls = %+v", calls)
	}

	// Author without repository write is forwarded to the factory, which checks whether they are the issue author.
	ff.mu.Lock()
	ff.result = "answered"
	ff.mu.Unlock()
	if got, res := chatPost(t, e, chatAnswerPath, answerPress(slackTeam, "U07", roomID, "use task check")); got != http.StatusOK || res != "answered" {
		t.Fatalf("linked non-writer (issue author): %d %s, want 200 answered", got, res)
	}

	// Unlinked user is refused before any factory call.
	if got, res := chatPost(t, e, chatAnswerPath, answerPress(slackTeam, "U99", roomID, "use task check")); got != http.StatusOK || res != "not_linked" {
		t.Fatalf("unlinked: %d %s, want 200 not_linked", got, res)
	}
	if len(ff.recorded()) != 2 {
		t.Fatalf("unlinked user reached factory: %+v", ff.recorded())
	}
}

func TestSlackAnswerMapsInvalidDraftAndDecisions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		errBody    string
		wantStatus int
		wantResult string
	}{
		{"invalid_draft", http.StatusBadRequest, `{"error":"invalid_draft"}`, http.StatusOK, "invalid_draft"},
		{"invalid_decisions", http.StatusConflict, `{"error":"invalid_decisions"}`, http.StatusOK, "invalid_decisions"},
		{"unexpected 500 stays unavailable", http.StatusInternalServerError, `{"error":"boom"}`, http.StatusServiceUnavailable, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ff, tasks := newFakeFactoryActs(t, "")
			ff.status = tc.status
			ff.errBody = tc.errBody
			links := &countingLinks{links: slackLinks()}
			gh := slackGitHub()
			e := setup(t, withSponsored(sponsoredP), slackActsRig(t, links, gh, tasks))

			got, res := chatPost(t, e, chatAnswerPath, answerPress(slackTeam, "U02", roomID, "use task check"))
			if got != tc.wantStatus || res != tc.wantResult {
				t.Fatalf("%d %s, want %d %s", got, res, tc.wantStatus, tc.wantResult)
			}
		})
	}
}
