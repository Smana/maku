// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
)

// asSlack is the Slack App's own token.
var asSlack = http.Header{"Authorization": {"Bearer slack-tok"}}

// slackAdvice is an ended task of dev1's on acme/web, on an install whose Slack App serves that repository,
// public ones only, and where U01DEV is linked to dev1 and U02PEER to dev2.
func slackAdvice(t *testing.T, st *fakeAdvice, dataClass string, f envelope.TaskFacts) env {
	t.Helper()
	r := repoRoom(roomID, "acme/web")
	r.Spec.Owner = "human:dev1"
	r.Spec.DataClass = dataClass
	entries := mustCatalogue(t)
	return setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, r)
		v.evs = []envelope.Event{{
			V: 1, Seq: 1, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now().UTC(),
			Payload: envelope.TaskStatePayload(f),
		}}
		s.Advice, s.AdviceEntries = st, entries
		s.Sponsored = fakeStaticAuth{p: authn.Principal{
			Kind:        envelope.ActorSystem,
			ID:          "system:slack-app",
			Sponsored:   true,
			AccessToken: "slack-tok",
			Expiry:      time.Now().Add(time.Hour),
		}}
		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{"slack|T01ABC|U01DEV": "dev1", "slack|T01ABC|U02PEER": "dev2"}}
		s.ChatProof = &ChatProof{
			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC"}},
			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
		}
	})
}

func TestTheSlackAppAsksOncePerTask(t *testing.T) {
	const no = `{"ask":false}`
	dm := "/api/rooms/" + roomID + "/advice/dm"
	st := newFakeAdvice()
	e := slackAdvice(t, st, "public", closedUnmerged())
	for _, c := range []struct {
		name, path string
		h          http.Header
		code       int
		body       string
	}{
		{"no person named", dm, asSlack, http.StatusForbidden, ""},
		{"a person signed in on the web", dm, header("dev1"), http.StatusForbidden, ""},
		{"somebody else's task", dm + "?user=U02PEER", asSlack, http.StatusOK, no},
		{"who started it", dm + "?user=U01DEV", asSlack, http.StatusOK, `{"ask":true,"why":"closed"}`},
		{"the same task, delivered twice", dm + "?user=U01DEV", asSlack, http.StatusOK, no},
	} {
		code, body := doReq(t, e, http.MethodPost, c.path, "", c.h)
		if code != c.code || (c.body != "" && strings.TrimSpace(body) != c.body) {
			t.Errorf("%s: %d %s, want %d %s", c.name, code, body, c.code, c.body)
		}
	}
	// The page still asks: the message is only another way to the same question.
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
		t.Errorf("the page after the message: %d %s", code, body)
	}
}

func TestTheSlackAppIsToldNothing(t *testing.T) {
	fine := closedUnmerged()
	fine.Phase = "Done"
	for _, c := range []struct {
		name, serves, dataClass string
		facts                   envelope.TaskFacts
	}{
		{"of a private task", "acme/web", "internal", closedUnmerged()},
		{"of a repository it does not serve", "acme/other", "public", closedUnmerged()},
		{"of a task that went well", "acme/web", "public", fine},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newFakeAdvice()
			e := slackAdvice(t, st, c.dataClass, c.facts)
			e.srv.SponsoredRepositories["system:slack-app"] = map[string]bool{c.serves: true}
			code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice/dm?user=U01DEV", "", asSlack)
			if code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
				t.Errorf("%d %s", code, body)
			}
			if len(st.dms) != 0 {
				t.Errorf("it used the day's message: %+v", st.dms)
			}
		})
	}
}
