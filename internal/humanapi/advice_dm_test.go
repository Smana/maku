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
	"github.com/Smana/maku/internal/store"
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
		s.Visibility = fakeVisibility(true)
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

func TestASwitchChangesAlone(t *testing.T) {
	const path = "/api/advice/switches"
	st := newFakeAdvice()
	e := slackAdvice(t, st, "public", closedUnmerged())
	for _, c := range []struct {
		name, path, body string
		h                http.Header
		code             int
		want             store.AdvicePrefs // dev1's, afterwards
	}{
		{"Stop asking, in Slack", path + "?user=U01DEV", `{"ask":false}`, asSlack, http.StatusNoContent, store.AdvicePrefs{Start: true}},
		{"the Slack App for nobody", path, `{"ask":true}`, asSlack, http.StatusForbidden, store.AdvicePrefs{Start: true}},
		{"for somebody not linked", path + "?user=U09NEW", `{"ask":true}`, asSlack, http.StatusForbidden, store.AdvicePrefs{Start: true}},
		{"on the web, both", path, `{"ask":true,"start":false}`, header("dev1"), http.StatusNoContent, store.AdvicePrefs{Ask: true}},
		{"neither", path, `{}`, header("dev1"), http.StatusBadRequest, store.AdvicePrefs{Ask: true}},
	} {
		if code, body := doReq(t, e, http.MethodPut, c.path, c.body, c.h); code != c.code {
			t.Errorf("%s: %d %s, want %d", c.name, code, body, c.code)
		}
		if got, _ := st.AdvicePrefs(t.Context(), "human:dev1"); got != c.want {
			t.Errorf("%s: dev1's switches are %+v, want %+v", c.name, got, c.want)
		}
	}
	// Once it is off, no message goes out.
	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", new(false), nil)
	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice/dm?user=U01DEV", "", asSlack); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Errorf("a message after Stop asking: %d %s", code, body)
	}
}
