// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

type memCommentDedup struct {
	mu   sync.Mutex
	rows map[string]store.ChatCommentDedup
}

func dedupKey(provider, workspace, channel, messageID string) string {
	return provider + "/" + workspace + "/" + channel + "/" + messageID
}

func (m *memCommentDedup) LookupChatCommentDedup(_ context.Context, provider, workspace, channel, messageID string) (string, int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[dedupKey(provider, workspace, channel, messageID)]
	if !ok {
		return "", 0, false, nil
	}
	return r.RoomID, r.Seq, true, nil
}

func (m *memCommentDedup) RecordChatCommentDedup(_ context.Context, d store.ChatCommentDedup, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]store.ChatCommentDedup{}
	}
	k := dedupKey(d.Provider, d.Workspace, d.Channel, d.MessageID)
	if _, exists := m.rows[k]; exists {
		return true, nil
	}
	m.rows[k] = d
	return false, nil
}

type replaceRedactor struct {
	secret string
}

func (r replaceRedactor) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	s := string(raw)
	if !strings.Contains(s, r.secret) {
		return raw, nil, nil
	}
	return json.RawMessage(strings.ReplaceAll(s, r.secret, "[REDACTED]")), []string{"test-secret"}, nil
}

func chatCommentsEnv(t *testing.T, allowPrivate bool, dataClass string, sealed bool, w *gitHubWorld, links chatLinkTable, dedup *memCommentDedup, mentions *fakeMentionStore, red Redactor) (env, *actLog) {
	t.Helper()
	r := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
		Spec: v1alpha1.RoomSpec{
			Owner:      "system:factory",
			Repository: "Smana/a",
			DataClass:  dataClass,
		},
		Status: v1alpha1.RoomStatus{Phase: "Active"},
	}
	sc := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(sc); err != nil {
		t.Fatal(err)
	}
	cl := fake.NewClientBuilder().WithScheme(sc).WithObjects(r).Build()
	acts := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", Sealed: sealed}}
	evs := []envelope.Event{
		{
			V: envelope.Version, ID: "ev1", Seq: 1, RoomID: roomID,
			Actor:   envelope.Actor{Kind: envelope.ActorHuman, ID: "human:dev1"},
			Type:    envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: "secret agent prompt", Delivery: envelope.DeliveryQueued}),
		},
		{
			V: envelope.Version, ID: "ev2", Seq: 2, RoomID: roomID,
			Actor:   envelope.Actor{Kind: envelope.ActorHuman, ID: "human:dev1"},
			Type:    envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTeamComment, Text: "Looks good from Web UI", Delivery: envelope.DeliveryNone, Via: "web"}),
		},
		{
			V: envelope.Version, ID: "ev3", Seq: 3, RoomID: roomID,
			Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
			Type:    envelope.StateChanged,
			Payload: envelope.Must(map[string]string{"kind": "task", "phase": "Running"}),
		},
	}
	if red == nil {
		red = replaceRedactor{secret: "\x00never"}
	}
	e := setup(t,
		withSponsored(sponsoredP, otherBot),
		w.option(),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = cl
			s.Log = &memLog{evs: evs, sealed: sealed}
			s.ChatProof = &ChatProof{
				Providers: []ProviderConfig{{
					Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam,
					Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate,
				}},
				Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
			}
			s.ChatLinks = links
			s.ChatCommentDedup = dedup
			s.Mentions = mentions
			s.SponsoredRepositories = map[string]map[string]bool{
				"system:slack-app": {"Smana/a": true},
			}
			s.Actor = &Actor{Log: dedupLog{acts}, Redactor: red, Rooms: cl}
		},
	)
	return e, acts
}

func TestChatCommentGet(t *testing.T) {
	t.Run("auth and input validation", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		e, _ := chatCommentsEnv(t, false, "public", false, w, nil, &memCommentDedup{}, newFakeMentionStore(), nil)
		// Non-chat sponsored principal and human caller are refused.
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/2", "other-bot", ""); code != http.StatusForbidden {
			t.Fatalf("other-bot = %d, want 403", code)
		}
		if code, _ := get(t, e, "/api/chat/comments/"+roomID+"/2", admin("boss")); code != http.StatusForbidden {
			t.Fatalf("human caller = %d, want 403", code)
		}
		for name, path := range map[string]string{
			"bad room":     "/api/chat/comments/not-a-room/2",
			"zero seq":     "/api/chat/comments/" + roomID + "/0",
			"negative seq": "/api/chat/comments/" + roomID + "/-1",
			"non-numeric":  "/api/chat/comments/" + roomID + "/abc",
		} {
			if code, _ := chatDo(t, e, http.MethodGet, path, "slack-app", ""); code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", name, code)
			}
		}
		// Unknown room or missing seq -> 404.
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/comments/7zzzzzzz/2", "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("missing room = %d, want 404", code)
		}
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/99", "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("missing seq = %d, want 404", code)
		}
		// Non-team_comment events (KindChat, StateChanged) are refused with 404.
		for _, seq := range []string{"1", "3"} {
			if code, out := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/"+seq, "slack-app", ""); code != http.StatusNotFound {
				t.Fatalf("non-team_comment seq %s = %d %v, want 404", seq, code, out)
			}
		}
	})

	t.Run("public room returns redacted comment and author", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		e, _ := chatCommentsEnv(t, false, "public", false, w, nil, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/2", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, body = %v", code, out)
		}
		if out["room"] != roomID || out["seq"] != float64(2) || out["author"] != "dev1" ||
			out["via"] != "web" || out["text"] != "Looks good from Web UI" || out["restricted"] != false {
			t.Fatalf("unexpected comment payload: %v", out)
		}
	})

	t.Run("private room enforces Lock 3", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		e, _ := chatCommentsEnv(t, false, "internal", false, w, nil, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/2", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, body = %v", code, out)
		}
		if out["room"] != roomID || out["seq"] != float64(2) || out["restricted"] != true {
			t.Fatalf("expected restricted stub, got %v", out)
		}
		for _, forbidden := range []string{"author", "via", "text"} {
			if _, ok := out[forbidden]; ok {
				t.Fatalf("restricted comment leaked field %q: %v", forbidden, out)
			}
		}
	})

	t.Run("private room with allowPrivateRepos returns comment", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		e, _ := chatCommentsEnv(t, true, "internal", false, w, nil, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/2", "slack-app", "")
		if code != http.StatusOK || out["restricted"] != false || out["text"] != "Looks good from Web UI" || out["author"] != "dev1" {
			t.Fatalf("allowPrivateRepos comment = %d %v", code, out)
		}
	})

	t.Run("empty repository, out-of-scope repository, and nil SponsoredRepositories fail closed with 404", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			repo      string
			sponsored map[string]map[string]bool
		}{
			{"empty repository (ad-hoc admin room)", "", map[string]map[string]bool{"system:slack-app": {"Smana/a": true}}},
			{"out-of-scope repository", "Smana/other", map[string]map[string]bool{"system:slack-app": {"Smana/a": true}}},
			{"nil SponsoredRepositories", "Smana/a", nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := world(map[string][]string{"Smana/a": {"dev1"}, "Smana/other": {"dev1"}})
				e, _ := chatCommentsEnv(t, false, "public", false, w, nil, &memCommentDedup{}, newFakeMentionStore(), nil)
				r := &v1alpha1.Room{
					ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
					Spec:       v1alpha1.RoomSpec{Owner: "human:boss", Repository: tc.repo, DataClass: "public"},
					Status:     v1alpha1.RoomStatus{Phase: "Active"},
				}
				sc := runtime.NewScheme()
				_ = v1alpha1.AddToScheme(sc)
				e.srv.Rooms = fake.NewClientBuilder().WithScheme(sc).WithObjects(r).Build()
				e.srv.SponsoredRepositories = tc.sponsored
				if code, out := chatDo(t, e, http.MethodGet, "/api/chat/comments/"+roomID+"/2", "slack-app", ""); code != http.StatusNotFound || out["result"] != "not_found" {
					t.Fatalf("got %d %v, want 404 not_found", code, out)
				}
			})
		}
	})
}

func TestChatCommentPost(t *testing.T) {
	const validBody = `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1764419000.000100","messageTS":"1764419001.000100","user":"U02","text":"Hey @dev2 and @dev1, check secret-xyz-@leaked please"}`

	t.Run("auth and input validation", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e, actLog := chatCommentsEnv(t, false, "public", false, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/comments", "other-bot", validBody); code != http.StatusForbidden {
			t.Fatalf("other-bot = %d, want 403", code)
		}
		for name, body := range map[string]string{
			"unknown field": `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1.1","messageTS":"1.2","user":"U02","text":"hi","workspace":"T01"}`,
			"bad room":      `{"room":"bad","channel":"C01TEAM","thread":"1.1","messageTS":"1.2","user":"U02","text":"hi"}`,
			"bad channel":   `{"room":"` + roomID + `","channel":"X01TEAM","thread":"1.1","messageTS":"1.2","user":"U02","text":"hi"}`,
			"slack DM chan": `{"room":"` + roomID + `","channel":"D01234567","thread":"1.1","messageTS":"1.2","user":"U02","text":"hi"}`,
			"bad thread":    `{"room":"` + roomID + `","channel":"C01TEAM","thread":"bad","messageTS":"1.2","user":"U02","text":"hi"}`,
			"bad messageTS": `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1.1","messageTS":"bad","user":"U02","text":"hi"}`,
			"bad user":      `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1.1","messageTS":"1.2","user":"bob","text":"hi"}`,
			"blank text":    `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1.1","messageTS":"1.2","user":"U02","text":"   "}`,
			"control char":  `{"room":"` + roomID + `","channel":"C01TEAM","thread":"1.1","messageTS":"1.2","user":"U02","text":"hi\u0007"}`,
		} {
			if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", body); code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", name, code)
			}
		}
		if len(actLog.drafts) != 0 {
			t.Fatalf("invalid requests appended %d drafts", len(actLog.drafts))
		}
	})

	t.Run("missing room returns 404", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e, _ := chatCommentsEnv(t, false, "public", false, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		body := strings.Replace(validBody, roomID, "7zzzzzzz", 1)
		if code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", body); code != http.StatusNotFound || out["result"] != "not_found" {
			t.Fatalf("missing room = %d %v, want 404 not_found", code, out)
		}
	})

	t.Run("private room without opt-in returns restricted", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e, actLog := chatCommentsEnv(t, false, "internal", false, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "restricted" {
			t.Fatalf("private room = %d %v, want 200 restricted", code, out)
		}
		if len(actLog.drafts) != 0 {
			t.Fatalf("restricted room appended %d drafts", len(actLog.drafts))
		}
		if !strings.Contains(scrape(t, e), `maku_rooms_team_comments_total{outcome="restricted",via="slack"} 1`) {
			t.Fatalf("missing restricted metric in:\n%s", scrape(t, e))
		}
	})

	t.Run("sealed room returns sealed", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e, actLog := chatCommentsEnv(t, false, "public", true, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "sealed" {
			t.Fatalf("sealed room = %d %v, want 200 sealed", code, out)
		}
		if len(actLog.drafts) != 0 {
			t.Fatalf("sealed room appended %d drafts", len(actLog.drafts))
		}
	})

	t.Run("unlinked and inactive users return not_linked", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			links    chatLinkTable
			inactive bool
			unlinked bool
		}{
			{"no chat_links row", chatLinkTable{}, false, false},
			{"inactive ZITADEL user", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, true, false},
			{"no GitHub link", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, false, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var unlinked []string
				if tc.unlinked {
					unlinked = []string{"dev1"}
				}
				w := world(map[string][]string{"Smana/a": {"dev1"}}, unlinked...)
				if tc.inactive {
					w.inactive["dev1"] = true
				}
				e, actLog := chatCommentsEnv(t, false, "public", false, w, tc.links, &memCommentDedup{}, newFakeMentionStore(), nil)
				code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
				if code != http.StatusOK || out["result"] != "not_linked" {
					t.Fatalf("got %d %v, want 200 not_linked", code, out)
				}
				if len(actLog.drafts) != 0 {
					t.Fatalf("unlinked user appended %d drafts", len(actLog.drafts))
				}
			})
		}
	})

	t.Run("GitHub read denial returns not_permitted and outage returns access_unverified", func(t *testing.T) {
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		wDenied := world(map[string][]string{"Smana/a": {"dev2"}})
		e, actLog := chatCommentsEnv(t, false, "public", false, wDenied, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "not_permitted" || len(actLog.drafts) != 0 {
			t.Fatalf("denied = %d %v drafts=%d, want 200 not_permitted", code, out, len(actLog.drafts))
		}

		wDown := world(map[string][]string{"Smana/a": {"dev1"}})
		wDown.down = true
		e2, actLog2 := chatCommentsEnv(t, false, "public", false, wDown, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out = chatDo(t, e2, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusServiceUnavailable || out["result"] != "access_unverified" || len(actLog2.drafts) != 0 {
			t.Fatalf("down = %d %v drafts=%d, want 503 access_unverified", code, out, len(actLog2.drafts))
		}
	})

	t.Run("records redacted comment, extracts mentions excluding self, and deduplicates repeats", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		dedup := &memCommentDedup{}
		mentions := newFakeMentionStore()
		red := replaceRedactor{secret: "secret-xyz-@leaked"}
		e, actLog := chatCommentsEnv(t, false, "public", false, w, links, dedup, mentions, red)

		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "recorded" || out["seq"] != float64(1) {
			t.Fatalf("first post = %d %v, want 200 recorded seq=1", code, out)
		}
		if len(actLog.drafts) != 1 {
			t.Fatalf("appended drafts = %d, want 1", len(actLog.drafts))
		}
		d := actLog.drafts[0]
		if d.Actor.Kind != envelope.ActorHuman || d.Actor.ID != "human:dev1" {
			t.Fatalf("actor = %+v, want human:dev1", d.Actor)
		}
		var mp envelope.MessagePayload
		if err := json.Unmarshal(d.Payload, &mp); err != nil {
			t.Fatal(err)
		}
		if mp.Kind != envelope.KindTeamComment || mp.Delivery != envelope.DeliveryNone || mp.Via != "slack" ||
			mp.ExternalID != "slack:C01TEAM:1764419001.000100" {
			t.Fatalf("payload = %+v", mp)
		}
		if strings.Contains(mp.Text, "secret-xyz") || !strings.Contains(mp.Text, "[REDACTED]") {
			t.Fatalf("text was not redacted before append: %q", mp.Text)
		}
		// Self (@dev1) and redacted (@leaked) must not be in mentions; only dev2.
		if len(mp.Mentions) != 1 || mp.Mentions[0] != "dev2" {
			t.Fatalf("mentions = %v, want [dev2]", mp.Mentions)
		}
		if len(mentions.rows) != 1 || mentions.rows[0].TargetLogin != "dev2" || mentions.rows[0].AuthorLogin != "dev1" || mentions.rows[0].Seq != 1 {
			t.Fatalf("stored mentions = %+v", mentions.rows)
		}

		// Repeat with same (channel, messageTS) returns duplicate without re-appending.
		code, out = chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "duplicate" || out["seq"] != float64(1) {
			t.Fatalf("repeat post = %d %v, want 200 duplicate seq=1", code, out)
		}
		if len(actLog.drafts) != 1 || len(mentions.rows) != 1 {
			t.Fatalf("repeat mutated drafts=%d mentions=%d", len(actLog.drafts), len(mentions.rows))
		}

		text := scrape(t, e)
		for _, want := range []string{
			`maku_rooms_team_comments_total{outcome="accepted",via="slack"} 1`,
			`maku_rooms_team_comments_total{outcome="duplicate",via="slack"} 1`,
			`maku_rooms_mentions_total{outcome="recorded",via="slack"} 1`,
		} {
			if !strings.Contains(text, want) {
				t.Errorf("missing metric %q in:\n%s", want, text)
			}
		}
	})

	t.Run("private room with allowPrivateRepos records comment", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e, actLog := chatCommentsEnv(t, true, "internal", false, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "recorded" || len(actLog.drafts) != 1 {
			t.Fatalf("allowPrivateRepos post = %d %v drafts=%d", code, out, len(actLog.drafts))
		}
	})

	t.Run("empty repository, out-of-scope repository, and nil SponsoredRepositories fail closed with 404", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			repo      string
			sponsored map[string]map[string]bool
		}{
			{"empty repository (ad-hoc admin room)", "", map[string]map[string]bool{"system:slack-app": {"Smana/a": true}}},
			{"out-of-scope repository", "Smana/other", map[string]map[string]bool{"system:slack-app": {"Smana/a": true}}},
			{"nil SponsoredRepositories", "Smana/a", nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := world(map[string][]string{"Smana/a": {"dev1"}, "Smana/other": {"dev1"}})
				links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
				e, actLog := chatCommentsEnv(t, false, "internal", true, w, links, &memCommentDedup{}, newFakeMentionStore(), nil)
				r := &v1alpha1.Room{
					ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
					Spec:       v1alpha1.RoomSpec{Owner: "human:boss", Repository: tc.repo, DataClass: "internal"},
					Status:     v1alpha1.RoomStatus{Phase: "Active"},
				}
				sc := runtime.NewScheme()
				_ = v1alpha1.AddToScheme(sc)
				e.srv.Rooms = fake.NewClientBuilder().WithScheme(sc).WithObjects(r).Build()
				e.srv.SponsoredRepositories = tc.sponsored
				code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
				if code != http.StatusNotFound || out["result"] != "not_found" || len(actLog.drafts) != 0 {
					t.Fatalf("got %d %v drafts=%d, want 404 not_found (no oracle)", code, out, len(actLog.drafts))
				}
			})
		}
	})

	t.Run("cross-room dedup omits the other room's seq", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		dedup := &memCommentDedup{rows: map[string]store.ChatCommentDedup{
			dedupKey("slack", slackTeam, "C01TEAM", "1764419001.000100"): {
				Provider: "slack", Workspace: slackTeam, Channel: "C01TEAM", MessageID: "1764419001.000100",
				RoomID: roomB, Seq: 42,
			},
		}}
		e, actLog := chatCommentsEnv(t, false, "public", false, w, links, dedup, newFakeMentionStore(), nil)
		code, out := chatDo(t, e, http.MethodPost, "/api/chat/comments", "slack-app", validBody)
		if code != http.StatusOK || out["result"] != "duplicate" || len(actLog.drafts) != 0 {
			t.Fatalf("cross-room dedup = %d %v drafts=%d, want 200 duplicate", code, out, len(actLog.drafts))
		}
		if _, hasSeq := out["seq"]; hasSeq {
			t.Fatalf("cross-room dedup leaked another room's seq: %v", out)
		}
	})
}
