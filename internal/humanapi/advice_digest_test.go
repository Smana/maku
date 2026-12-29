// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

type fakeStaticAuth struct{ p authn.Principal }

func (f fakeStaticAuth) Authenticate(_ context.Context, _ string) (authn.Principal, error) {
	return f.p, nil
}

type fakeChatLinkLookup struct {
	links map[string]string // provider|workspace|user -> sub
}

func (f fakeChatLinkLookup) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	sub, ok := f.links[provider+"|"+workspace+"|"+user]
	return sub, ok, nil
}

func TestAdviceDigestMaintainerOnlyAndAggregateOnly(t *testing.T) {
	st := newFakeAdvice()
	_ = st.AnswerAdvice(t.Context(), "human:alice", roomID, "off_course")
	_ = st.AnswerAdvice(t.Context(), "human:bob", roomID, "not_done")
	_, _ = st.OfferTip(t.Context(), store.Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID})
	_, _ = st.ActOnTip(t.Context(), "human:alice", "acme/web", "scope", "used")
	_, _ = st.OfferTip(t.Context(), store.Tip{Principal: "human:bob", Repository: "acme/web", Entry: "acceptance-check", Pain: "not_done", RoomID: roomID})
	_, _ = st.ActOnTip(t.Context(), "human:bob", "acme/web", "acceptance-check", "kept")

	r := repoRoom(roomID, "acme/web")
	entries := mustCatalogue(t)
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"acme/web": {"alice", "bob"}})
		w.writes = map[string][]string{"acme/web": {"bob"}}
		w.gate(s)
		s.Rooms = roomClient(t, r)
		s.Advice, s.AdviceEntries = st, entries
		s.Sponsored = fakeStaticAuth{p: authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}}
		s.SponsoredRepositories = map[string]map[string]bool{
			"system:slack-app": {"acme/web": true},
		}
	})

	// Non-maintainer human gets 403.
	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", as("alice", false)); code != http.StatusForbidden {
		t.Fatalf("non-maintainer got %d, want 403", code)
	}

	// Maintainer gets 200 with aggregate counts only and zero individual identifiers.
	code, body := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", as("bob", false))
	if code != http.StatusOK {
		t.Fatalf("maintainer got %d: %s", code, body)
	}
	for _, forbidden := range []string{"alice", "bob", "human:", roomID} {
		if strings.Contains(body, forbidden) {
			t.Errorf("digest leaked individual identifier %q: %s", forbidden, body)
		}
	}
	var got adviceDigestAnswer
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode digest: %v", err)
	}
	if got.Repository != "acme/web" || got.Days != 7 || got.Answers["off_course"] != 1 || got.Answers["not_done"] != 1 ||
		got.TipsOffered != 2 || got.TipsUsed != 1 || got.TipsKept != 1 {
		t.Fatalf("unexpected digest: %+v", got)
	}

	// Sponsored chat app allowed for acme/web gets 200; disallowed repo gets 403.
	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/web&days=7", "", http.Header{"Authorization": {"Bearer slack-tok"}}); code != http.StatusOK {
		t.Fatalf("sponsored allowed repo got %d, want 200", code)
	}
	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/digest?repository=acme/other&days=7", "", http.Header{"Authorization": {"Bearer slack-tok"}}); code != http.StatusForbidden {
		t.Fatalf("sponsored disallowed repo got %d, want 403", code)
	}

	// Bad parameters get 400.
	for _, path := range []string{
		"/api/advice/digest",
		"/api/advice/digest?repository=not-a-repo",
		"/api/advice/digest?repository=acme/web&days=0",
		"/api/advice/digest?repository=acme/web&days=91",
	} {
		if code, _ := doReq(t, e, http.MethodGet, path, "", as("bob", false)); code != http.StatusBadRequest {
			t.Errorf("%s got %d, want 400", path, code)
		}
	}
}

func TestAdviceDelegatedChatCaller(t *testing.T) {
	st := newFakeAdvice()
	r := repoRoom(roomID, "acme/web")
	r.Spec.Owner = "human:dev1"
	r.Spec.DataClass = "public"
	entries := mustCatalogue(t)
	slackPrincipal := authn.Principal{Kind: envelope.ActorHuman, ID: "system:slack-app", Sponsored: true, Expiry: time.Now().Add(time.Hour)}

	e := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, r)
		v.evs = []envelope.Event{{
			V: 1, Seq: 1, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now().UTC(),
			Payload: envelope.TaskStatePayload(closedUnmerged()),
		}}
		s.Advice, s.AdviceEntries = st, entries
		s.Sponsored = fakeStaticAuth{p: slackPrincipal}
		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{
			"slack|T01ABC|U01DEV":  "dev1",
			"slack|T01ABC|U02PEER": "dev2",
		}}
		s.ChatProof = &ChatProof{
			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC", AllowPrivateRepos: false}},
			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
		}
	})

	h := http.Header{"Authorization": {"Bearer slack-tok"}}
	// Missing ?user= is refused.
	if code, _ := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", h); code != http.StatusForbidden {
		t.Fatalf("missing user: got %d, want 403", code)
	}
	// Linked starter gets ask:true.
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U01DEV", "", h); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
		t.Fatalf("linked starter GET: %d %s", code, body)
	}
	// Linked teammate gets ask:false.
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U02PEER", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("linked teammate GET: %d %s", code, body)
	}
	// Starter answers via Slack delegation -> tip returned, then kept via /api/advice/tips.
	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusOK || !strings.Contains(body, `"entry":"scope"`) {
		t.Fatalf("linked starter POST answer: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips?user=U01DEV", `{"repository":"acme/web","entry":"scope","act":"kept","room":"`+roomID+`"}`, h); code != http.StatusNoContent {
		t.Fatalf("linked starter POST tip: %d, want 204", code)
	}

	// Lock 3: internal/private room with AllowPrivateRepos=false returns ask=false on GET and 403 on POST.
	privRoom := repoRoom("bbbbbbbb", "acme/web")
	privRoom.Spec.Owner = "human:dev1"
	privRoom.Spec.DataClass = "internal"
	ePriv := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, privRoom)
		v.evs = []envelope.Event{{
			V: 1, Seq: 1, RoomID: "bbbbbbbb", Type: envelope.StateChanged, TS: time.Now().UTC(),
			Payload: envelope.TaskStatePayload(closedUnmerged()),
		}}
		s.Advice, s.AdviceEntries = newFakeAdvice(), entries
		s.Sponsored = fakeStaticAuth{p: slackPrincipal}
		s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"acme/web": true}}
		s.ChatLinks = fakeChatLinkLookup{links: map[string]string{"slack|T01ABC|U01DEV": "dev1"}}
		s.ChatProof = &ChatProof{
			Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC", AllowPrivateRepos: false}},
			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
		}
	})
	if code, body := doReq(t, ePriv, http.MethodGet, "/api/rooms/bbbbbbbb/advice?user=U01DEV", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("Lock 3 GET: %d %s", code, body)
	}
	if code, _ := doReq(t, ePriv, http.MethodPost, "/api/rooms/bbbbbbbb/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusForbidden {
		t.Fatalf("Lock 3 POST: %d, want 403", code)
	}
}
